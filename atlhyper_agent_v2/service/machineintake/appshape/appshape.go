// Package appshape 整理外面的机器上的应用送来的一批数据：链路、指标、日志。
//
// 送来的一切都不可信：应用可以自称是集群里的某个服务、某个 Pod、某台节点。所以
//   - 资源上只留认得的几样；命名空间写成 K8s 里不可能有的（machine.OutsideNamespaceOf），与集群里同名的服务永远是两个
//   - 是哪台机器只看主控按令牌认的
//   - 指标只留应用该有的那几类：别的名字会被当成入口、节点、集群自己的
//   - 每一样都有上限，写得不成样子的那一条不要，别的照收（一条写坏了，采集器会把整批退回来）
//
// ⛔ 内容不进我们自己的日志与报错。
package appshape

import (
	"strings"
	"time"

	common "go.opentelemetry.io/proto/otlp/common/v1"
	resource "go.opentelemetry.io/proto/otlp/resource/v1"
	"google.golang.org/protobuf/proto"

	"AtlHyper/atlhyper_agent_v2/service/machineintake/otlpbody"
	"AtlHyper/atlhyper_agent_v2/service/machineintake/quota"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/machine"
)

const (
	maxWord       = 256      // 键、标签的值、资源属性
	maxName       = 1024     // 一段的名字
	maxValue      = 16 << 10 // 一个属性的值、一条日志的正文
	maxAttributes = 128      // 一段、一条日志上最多几个属性（各语言 SDK 的默认上限）
	maxLabels     = 32       // 一个指标的数据点上最多几个标签
	maxInside     = 128      // 一段里最多几个事件、几个关联
)

// Sender 哪台机器：主控按令牌认的
type Sender struct {
	Name, ID string
	// Admits 这台机器上的这个服务（命名空间、名字、环境）收不收；为 nil 时都收
	Admits func(service string) bool
}

// Batch 整理好的一批，分成几份：收得下的才写回去
type Batch struct {
	items []quota.Item
	// encode 只写 keep 里为真的那几份；一份都没有时写出来是空的
	encode func(keep []bool) proto.Message
}

// Items 分成的几份；一条链路是一份，要么整条收、要么整条不收
func (b Batch) Items() []quota.Item { return b.items }

// Encode 把收得下的写回 OTLP；不压缩，只送给同一个 Pod 里的采集器
func (b Batch) Encode(keep []bool) ([]byte, error) { return proto.Marshal(b.encode(keep)) }

// decode 解开并读进 into
func decode(body []byte, encoding string, into proto.Message) error {
	raw, err := otlpbody.Unpack(body, encoding)
	if err != nil {
		return err
	}
	if proto.Unmarshal(raw, into) != nil {
		return otlpbody.ErrUnreadable
	}
	return nil
}

// 资源属性里留下的：应用说自己是谁、哪一版、用什么写的。⛔ 不留 host.*、k8s.*、container.*，也不留命令行（里面可能有密码）
var (
	keptResource         = append(append(append(apm.ResAttrServiceVersion.Names(), apm.ResAttrServiceInstance.Names()...), apm.ResAttrEnvironment.Names()...), apm.ResAttrServiceName.Names()...)
	keptResourceFamilies = []string{"telemetry.", "process.runtime.", "vcs."}
)

const unknownService = "unknown_service" // OTel 规定的：没说自己叫什么

// identity 一份数据是谁的
type identity struct {
	resource *resource.Resource
	refused  bool // 这台机器上的服务太多了，这一个不收
}

// identify 重写资源：应用说的只留认得的几样，命名空间与是哪台机器由我们写
func identify(in *resource.Resource, from Sender) identity {
	kept, declared := map[string]string{}, ""
	order := []string{}
	for _, a := range in.GetAttributes() {
		value := otlpbody.Tidy(a.Value.GetStringValue(), maxWord)
		if a.Key == apm.ResAttrServiceNamespace.Name {
			declared = value
		}
		if value == "" || !keepsResource(a.Key) || len(order) >= maxLabels {
			continue
		}
		if _, twice := kept[a.Key]; !twice {
			kept[a.Key], order = value, append(order, a.Key)
		}
	}
	if kept[apm.ResAttrServiceName.Name] == "" {
		kept[apm.ResAttrServiceName.Name], order = unknownService, append(order, apm.ResAttrServiceName.Name)
	}
	out := &resource.Resource{}
	add := func(key, value string) {
		out.Attributes = append(out.Attributes, &common.KeyValue{Key: key, Value: &common.AnyValue{Value: &common.AnyValue_StringValue{StringValue: value}}})
	}
	for _, key := range order { // 次序固定：重送的写出来要一样
		add(key, kept[key])
	}
	namespace := machine.OutsideNamespaceOf(declared)
	add(apm.ResAttrServiceNamespace.Name, namespace)
	add(apm.ResAttrHostName.Name, from.Name)
	add(apm.ResAttrHostID.Name, from.ID)
	service := apm.ServiceNodeID(namespace, kept[apm.ResAttrServiceName.Name], apm.ResAttrEnvironment.From(kept))
	return identity{resource: out, refused: from.Admits != nil && !from.Admits(service)}
}

func keepsResource(key string) bool {
	for _, k := range keptResource {
		if k == key {
			return true
		}
	}
	for _, family := range keptResourceFamilies {
		if strings.HasPrefix(key, family) {
			return len(key) <= maxWord
		}
	}
	return false
}

// tidyAttributes 数据自己的属性：自称在哪个 Pod、哪台节点的去掉，太长的截掉，太多的不要
func tidyAttributes(in []*common.KeyValue, most, longest int) []*common.KeyValue {
	out := make([]*common.KeyValue, 0, min(len(in), most))
	for _, a := range in {
		if len(out) >= most {
			break
		}
		if a == nil || a.Key == "" || strings.HasPrefix(a.Key, "k8s.") {
			continue
		}
		value, ok := tidyValue(a.Value, longest)
		if !ok {
			continue
		}
		out = append(out, &common.KeyValue{Key: otlpbody.Tidy(a.Key, maxWord), Value: value})
	}
	return out
}

// tidyValue 文字截到 longest；一串、一组的太大时整个不要
func tidyValue(v *common.AnyValue, longest int) (*common.AnyValue, bool) {
	if s, ok := v.GetValue().(*common.AnyValue_StringValue); ok {
		return &common.AnyValue{Value: &common.AnyValue_StringValue{StringValue: otlpbody.Tidy(s.StringValue, longest)}}, true
	}
	return v, v != nil && proto.Size(v) <= longest
}

// moment 这个时刻收不收；没写的按现在算
func moment(nanos uint64, now time.Time) (time.Time, bool) {
	if nanos == 0 {
		return now, true
	}
	at := time.Unix(0, int64(nanos)).UTC()
	return at, !at.Before(now.Add(-quota.MaxAge)) && !at.After(now.Add(quota.MaxAhead))
}

// idOf 编号的长度对才留
func idOf(id []byte, length int) []byte {
	if len(id) != length {
		return nil
	}
	return id
}

const (
	traceIDLength = 16
	spanIDLength  = 8
)

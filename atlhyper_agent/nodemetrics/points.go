package nodemetrics

import (
	"regexp"
	"slices"
	"strings"
	"time"

	dto "github.com/prometheus/client_model/go"
	"go.opentelemetry.io/collector/pdata/pcommon"
	"go.opentelemetry.io/collector/pdata/pmetric"

	"AtlHyper/model_v3/metrics"
)

// scope 写成谁给的：查询不看这一项，与以前存下的保持一样
const scope = "github.com/open-telemetry/opentelemetry-collector-contrib/receiver/prometheusreceiver"

const labelNodeName = "nodename"

// addedLabels 抓取给每个目标加的标签；读到的里面有同名的，前面加 exported_（node_uname_info 自己就有 nodename）
var addedLabels = []string{"instance", "job", labelNodeName}

// unwanted 丢哪些与「抓已有的 node_exporter」那条路用同一份（model_v3/metrics）
var unwanted = regexp.MustCompile("^(?:" + metrics.NodeExporterContainerNICs + "|" + metrics.NodeExporterEmptyDisks + ")$") // 指标名;device

func setOf(names []string) map[string]bool {
	set := map[string]bool{}
	for _, name := range names {
		set[name] = true
	}
	return set
}

// writer 把读到的写成指标，写法照着 prometheus 接收器（contrib v0.151.0，internal/transaction.go 与 metricfamily.go）
type writer struct {
	job, nodeName string // 外面的机器没有 nodeName
	version       string // 采集器的库是哪一版
	wanted        map[string]bool
	rootDevice    string // 不为空时，/dev/root 换成它
}

func (w writer) write(families []*dto.MetricFamily, original map[string]string, at time.Time) pmetric.Metrics {
	out := pmetric.NewMetrics()
	resource := out.ResourceMetrics().AppendEmpty()
	w.resource(resource.Resource().Attributes())
	group := resource.ScopeMetrics().AppendEmpty()
	group.Scope().SetName(scope)
	group.Scope().SetVersion(w.version)

	stamp := stampOf(at)
	for _, family := range families {
		if !w.wanted[family.GetName()] {
			continue
		}
		restoreChipNames(family, original)
		points := pmetric.NewNumberDataPointSlice()
		for _, m := range family.Metric {
			if value, ok := reading(m); ok && !unwanted.MatchString(family.GetName()+";"+labelValue(m, labelDevice)) {
				point := points.AppendEmpty()
				point.SetTimestamp(stamp)
				point.SetDoubleValue(value)
				w.labels(m, point.Attributes())
			}
		}
		if points.Len() == 0 {
			continue
		}
		metric := group.Metrics().AppendEmpty()
		metric.SetName(family.GetName())
		metric.SetDescription(family.GetHelp())
		if family.GetType() != dto.MetricType_COUNTER {
			points.MoveAndAppendTo(metric.SetEmptyGauge().DataPoints()) // 没有写类型的也算当前值
			continue
		}
		sum := metric.SetEmptySum()
		sum.SetAggregationTemporality(pmetric.AggregationTemporalityCumulative)
		sum.SetIsMonotonic(true)
		points.MoveAndAppendTo(sum.DataPoints())
	}
	return out
}

// resource 写明是谁送的、哪台节点
func (w writer) resource(attrs pcommon.Map) {
	attrs.PutStr("service.name", w.job)
	if w.nodeName != "" { // 外面的机器在资源上写的，Station 一样都不留
		attrs.PutStr("server.address", w.nodeName)
		attrs.PutStr("service.instance.id", w.nodeName)
		attrs.PutStr("server.port", "") // 机器名里没有端口
		attrs.PutStr("url.scheme", "http")
	}
}

// stampOf 抓取的时刻只精确到毫秒
func stampOf(at time.Time) pcommon.Timestamp {
	return pcommon.NewTimestampFromTime(at.Truncate(time.Millisecond))
}

// reading 直方图与分位数不要：节点的指标里没有
func reading(m *dto.Metric) (float64, bool) {
	switch {
	case m.Counter != nil:
		return m.Counter.GetValue(), true
	case m.Gauge != nil:
		return m.Gauge.GetValue(), true
	case m.Untyped != nil:
		return m.Untyped.GetValue(), true
	}
	return 0, false
}

func labelValue(m *dto.Metric, name string) string {
	for _, label := range m.Label {
		if label.GetName() == name {
			return label.GetValue()
		}
	}
	return ""
}

// labels 按名字排好先后：库里一条序列认的是标签与它们的先后。空的不写，Prometheus 里空的就是没有
func (w writer) labels(m *dto.Metric, to pcommon.Map) {
	type label struct{ name, value string }
	var all []label
	if w.nodeName != "" {
		all = append(all, label{labelNodeName, w.nodeName})
	}
	for _, l := range m.Label {
		name, value := l.GetName(), l.GetValue()
		if slices.Contains(addedLabels, name) && (name != labelNodeName || w.nodeName != "") {
			name = "exported_" + name
		}
		if name == labelDevice && value == kernelRootName && w.rootDevice != "" {
			value = w.rootDevice
		}
		if value != "" {
			all = append(all, label{name, value})
		}
	}
	slices.SortFunc(all, func(a, b label) int { return strings.Compare(a.name, b.name) })
	to.EnsureCapacity(len(all))
	for _, l := range all {
		to.PutStr(l.name, l.value)
	}
}

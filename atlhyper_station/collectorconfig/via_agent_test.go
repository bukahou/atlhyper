package collectorconfig

import (
	"context"
	"maps"
	"testing"

	"github.com/open-telemetry/opentelemetry-collector-contrib/processor/transformprocessor"
	"go.opentelemetry.io/collector/confmap"
	"go.opentelemetry.io/collector/consumer/consumertest"
	"go.opentelemetry.io/collector/pdata/ptrace"
	"go.opentelemetry.io/collector/processor/processortest"
	"sigs.k8s.io/yaml"

	"AtlHyper/atlhyper_agent/podintake/sender"
)

const (
	machinePod = ""           // 用机器网络的：连过来的是机器的地址，对不上哪个 Pod
	nodeIP     = "192.0.2.10" // 那台机器的地址
	soonAfter  = "2026-12-30T07:00:10Z"
	longBefore = "2026-11-01T00:00:00Z"
)

var podsWithAddress = append([]map[string]string{
	{"k8s.pod.name": "pay-1", "k8s.pod.uid": "u-pay", "k8s.pod.ip": "10.42.0.7", "k8s.namespace.name": "shop", "k8s.node.name": "node-1", "k8s.deployment.name": "pay",
		"k8s.pod.start_time": "2026-12-20T00:00:00Z", "containers": "1", "image": "registry.example.com/shop/pay"},
	{"k8s.pod.name": "relay-1", "k8s.pod.uid": "u-relay", "k8s.pod.ip": "10.42.0.8", "k8s.namespace.name": "relay", "k8s.node.name": "node-1", "k8s.deployment.name": "relay",
		"k8s.pod.start_time": "2026-12-20T00:00:00Z", "containers": "1", "image": "docker.io/otel/opentelemetry-collector-contrib"},
	// 用机器网络的：认 Pod 的部件按 k8s.pod.ip 对时也会把它登记在机器的地址上
	{"k8s.pod.name": "cni-1", "k8s.pod.uid": "u-cni", "k8s.pod.ip": nodeIP, "k8s.namespace.name": "kube-system", "k8s.node.name": "node-1", "k8s.daemonset.name": "cni",
		"k8s.pod.start_time": "2026-12-20T00:00:00Z", "containers": "1", "image": "registry.example.com/cni"},
}, forwardingPods...)

// 经本节点的 Agent 转来的，与应用直接送来的一个字不差：没有带 Pod 信息的、自己写了一部分的、采集器转来的、用机器网络的都一样
func TestViaAgent_SameAsDirect(t *testing.T) {
	withPods(t, podsWithAddress...)
	for name, resource := range map[string]map[string]string{
		"什么都没说":          {"service.name": "pay"},
		"写了命名空间与版本":      {"service.name": "pay", "k8s.namespace.name": "billing", "service.version": "9"},
		"写了 Pod 名":       {"service.name": "pay", "k8s.pod.name": "cart-1"},
		"写了 Pod 的地址":     {"service.name": "pay", "k8s.pod.ip": "10.42.0.7"},
		"写了一个对不上的地址":     {"service.name": "pay", "k8s.pod.ip": "10.99.0.1"},
		"写了自己的镜像名":       {"service.name": "pay", "container.image.name": "shop/pay"},
		"写了 UID，另一个 Pod": {"service.name": "pay", "k8s.pod.uid": "u-cart"},
	} {
		for pod, address := range map[string]string{"pay-1": "10.42.0.7", "relay-1": "10.42.0.8", machinePod: ""} {
			direct := sentBy(t, pod, resource)
			stamped := maps.Clone(resource)
			if address != "" { // 用机器网络的，Agent 不写
				stamped[sender.PodIP], stamped[sender.CreatedBefore] = address, soonAfter
			}
			if got := sentBy(t, machinePod, stamped); !maps.Equal(got, direct) {
				t.Errorf("%s，从 %q 来：\n经 Agent %v\n直接送   %v", name, pod, got, direct)
			}
		}
	}
	placed := sentBy(t, machinePod, map[string]string{"service.name": "pay", sender.PodIP: "10.42.0.7", sender.CreatedBefore: soonAfter})
	if placed["k8s.deployment.name"] != "pay" || placed["service.version"] != "1.2.3" { // 对照：上面那些不是两边都空着才一样
		t.Errorf("认不出是 pay：%v", placed)
	}
}

// 攒着的那一阵里地址给了新的 Pod：不记到新的头上
func TestViaAgent_AddressWentToAnotherPod(t *testing.T) {
	withPods(t, podsWithAddress...)
	got := sentBy(t, machinePod, map[string]string{"service.name": "old", sender.PodIP: "10.42.0.7", sender.CreatedBefore: longBefore})
	if want := map[string]string{"service.name": "old", "cluster.name": "cluster-1", "k8s.cluster.name": "cluster-1"}; !maps.Equal(got, want) {
		t.Errorf("得到 %v", got)
	}
	// 时间不是 UTC 写法的不比：比错了会把好的也拿掉
	withPods(t, map[string]string{"k8s.pod.name": "tz-1", "k8s.pod.ip": "10.42.0.9", "k8s.deployment.name": "tz", "k8s.pod.start_time": "2026-12-30T16:00:00+09:00"})
	if got := sentBy(t, machinePod, map[string]string{"service.name": "tz", sender.PodIP: "10.42.0.9", sender.CreatedBefore: soonAfter}); got["k8s.deployment.name"] != "tz" {
		t.Errorf("别的写法的时间：%v", got)
	}
}

// 上面用的是照着写的一套，这里拿真的 transform 部件对一遍：认 Pod 之前、之后那两步，同样的资源结果要一样
func TestEmulator_SameAsRealProcessor(t *testing.T) {
	layout := sampleParams().layout()
	whole := map[string]string{"service.name": "pay", "k8s.pod.name": "pay-1", "k8s.pod.uid": "u-pay", "k8s.deployment.name": "pay", "k8s.namespace.name": "shop", "k8s.node.name": "node-1",
		"container.image.tag": "1.2.3", "k8s.pod.start_time": "2026-12-20T00:00:00Z", "k8s.pod.ip": "10.42.0.7"}
	with := func(more ...string) map[string]string {
		all := maps.Clone(whole)
		for i := 0; i < len(more); i += 2 {
			all[more[i]] = more[i+1]
		}
		return all
	}
	for _, name := range []string{processorBeforePodInfo, processorAfterPodInfo} {
		step := layout.Processors[name].(transform)
		real := realTransform(t, step)
		for what, resource := range map[string]map[string]string{
			"空的": {}, "只有服务名": {"service.name": "pay"}, "补全了的": whole,
			"Agent 写的": {"service.name": "pay", sender.PodIP: "10.42.0.7", sender.CreatedBefore: soonAfter, "container.image.name": "shop/pay"},
			"认出来了":     with(scratchUnplaced, "yes", sender.CreatedBefore, soonAfter, scratchImage, "shop/pay"),
			"是新的 Pod":  with(scratchUnplaced, "yes", sender.CreatedBefore, longBefore, scratchOwn+"3", "billing"),
			"是采集器":     with(scratchUnplaced, "yes", attributeImageName, "docker.io/otel/opentelemetry-collector-contrib", scratchOwn+"5", "7"),
			"标签是采集器":   with(scratchUnplaced, "yes", scratchLabel+"0", "alloy"),
			"别的时区":     with(scratchUnplaced, "yes", sender.CreatedBefore, soonAfter, "k8s.pod.start_time", "2026-12-30T16:00:00+09:00"),
		} {
			emulated := transformedBy(t, step.Traces, flowPoint{resource: cloned(resource), attrs: map[string]string{}}).resource
			if got := real(resource); !maps.Equal(got, emulated) {
				t.Errorf("%s，%s：\n真的 %v\n照写 %v", name, what, got, emulated)
			}
		}
	}
}

// realTransform 用编在 Agent 里的那个 transform 部件，按 Station 的配置做一遍
func realTransform(t *testing.T, step transform) func(map[string]string) map[string]string {
	t.Helper()
	content, err := yaml.Marshal(step)
	if err != nil {
		t.Fatal(err)
	}
	retrieved, err := confmap.NewRetrievedFromYAML(content)
	if err != nil {
		t.Fatal(err)
	}
	conf, err := retrieved.AsConf()
	if err != nil {
		t.Fatal(err)
	}
	factory := transformprocessor.NewFactory()
	cfg := factory.CreateDefaultConfig()
	if err := conf.Unmarshal(cfg); err != nil {
		t.Fatal(err)
	}
	sink := new(consumertest.TracesSink)
	processor, err := factory.CreateTraces(t.Context(), processortest.NewNopSettings(factory.Type()), cfg, sink)
	if err != nil {
		t.Fatal(err)
	}
	return func(resource map[string]string) map[string]string {
		sink.Reset()
		td := ptrace.NewTraces()
		rs := td.ResourceSpans().AppendEmpty()
		for key, value := range resource {
			rs.Resource().Attributes().PutStr(key, value)
		}
		rs.ScopeSpans().AppendEmpty().Spans().AppendEmpty()
		if err := processor.ConsumeTraces(context.Background(), td); err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for key, value := range sink.AllTraces()[0].ResourceSpans().At(0).Resource().Attributes().All() {
			out[key] = value.AsString()
		}
		return out
	}
}

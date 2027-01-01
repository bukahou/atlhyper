package collectorconfig

import (
	"maps"
	"regexp"
	"strings"
	"testing"
)

var (
	setAny       = regexp.MustCompile(`^set\(attributes\["([^"]+)"\], (attributes\["([^"]+)"\]|"([^"]*)")\)$`)
	deleteAny    = regexp.MustCompile(`^delete_key\(attributes, "([^"]+)"\)$`)
	deleteMatch  = regexp.MustCompile(`^delete_matching_keys\(attributes, "((?:\\.|[^"\\])*)"\)$`)
	isNil        = regexp.MustCompile(`^attributes\["([^"]+)"\] (==|!=) nil$`)
	isLater      = regexp.MustCompile(`^attributes\["([^"]+)"\] > attributes\["([^"]+)"\]$`)
	matchesRegex = regexp.MustCompile(`^IsMatch\(attributes\["([^"]+)"\], "((?:\\.|[^"\\])*)"\)$`)
)

// resourceStatement 资源上的一条语句照 pkg/ottl 做：set 的值取不到时什么都不做，IsMatch 与比大小对没有的属性为假。不认识的写法返回假。
// 与真的部件一不一样由 TestEmulator_SameAsRealProcessor 核对
func resourceStatement(t *testing.T, statement string, attrs map[string]string) bool {
	t.Helper()
	action, where, conditional := strings.Cut(statement, " where ")
	run := func() bool { return true }
	if m := setAny.FindStringSubmatch(action); m != nil {
		run = func() bool {
			value, ok := attrs[m[3]]
			if m[3] == "" {
				value, ok = m[4], true
			}
			if ok {
				attrs[m[1]] = value
			}
			return true
		}
	} else if m := deleteAny.FindStringSubmatch(action); m != nil {
		run = func() bool { delete(attrs, m[1]); return true }
	} else if m := deleteMatch.FindStringSubmatch(action); m != nil {
		pattern := regexp.MustCompile(ottlString(t, `"`+m[1]+`"`))
		run = func() bool {
			maps.DeleteFunc(attrs, func(key, _ string) bool { return pattern.MatchString(key) })
			return true
		}
	} else {
		return false
	}
	if conditional {
		for _, condition := range strings.Split(where, " and ") {
			if m := isNil.FindStringSubmatch(condition); m != nil {
				if _, ok := attrs[m[1]]; ok != (m[2] == "!=") {
					return true
				}
			} else if m := isLater.FindStringSubmatch(condition); m != nil {
				left, ok := attrs[m[1]]
				right, also := attrs[m[2]]
				if !ok || !also || left <= right {
					return true
				}
			} else if m := matchesRegex.FindStringSubmatch(condition); m != nil {
				value, ok := attrs[m[1]]
				if !ok || !regexp.MustCompile(ottlString(t, `"`+m[2]+`"`)).MatchString(value) {
					return true
				}
			} else {
				return false
			}
		}
	}
	return run()
}

// sentBy 一份资源从某个 Pod 连过来，经链路、日志、指标三条管道各走一遍，结果必须一样
func sentBy(t *testing.T, pod string, resource map[string]string) map[string]string {
	t.Helper()
	c := sampleParams().layout()
	results := map[string]map[string]string{}
	for _, id := range []string{"traces", "logs", "metrics"} {
		p := flowPoint{connection: pod, resource: cloned(resource), attrs: map[string]string{}}
		for _, name := range c.Service.Pipelines[id].Processors {
			switch processor := c.Processors[name].(type) {
			case k8sAttributes:
				attachPod(processor, p.resource, p.connection)
			case resourceProcessor:
				applyResource(processor, p.resource)
			case transform:
				if name == processorBeforePodInfo || name == processorAfterPodInfo {
					groups := map[string][]statementsGroup{"traces": processor.Traces, "logs": processor.Logs, "metrics": processor.Metrics}
					p = transformedBy(t, groups[id], p)
				}
			}
		}
		results[id] = p.resource
	}
	for _, id := range []string{"logs", "metrics"} {
		if !maps.Equal(results[id], results["traces"]) {
			t.Errorf("%s 与链路的不一样：%v，%v", id, results[id], results["traces"])
		}
	}
	return results["traces"]
}

func withPods(t *testing.T, pods ...map[string]string) {
	t.Helper()
	old := clusterPods
	t.Cleanup(func() { clusterPods = old })
	clusterPods = append(append([]map[string]string{}, old...), pods...)
}

// 应用的 Pod 与几种采集器的 Pod；都只有一个容器，sidecar 那种另说
var forwardingPods = []map[string]string{
	{"k8s.pod.name": "cart-1", "k8s.pod.uid": "u-cart", "k8s.namespace.name": "shop", "k8s.node.name": "node-1", "k8s.deployment.name": "cart",
		"containers": "1", "image": "registry.example.com/shop/cart"},
	{"k8s.pod.name": "gateway-collector-1", "k8s.pod.uid": "u-gw", "k8s.namespace.name": "observability", "k8s.node.name": "node-2", "k8s.deployment.name": "gateway-collector",
		"containers": "1", "image": "docker.io/otel/opentelemetry-collector-contrib"},
	{"k8s.pod.name": "alloy-x", "k8s.pod.uid": "u-alloy", "k8s.namespace.name": "observability", "k8s.node.name": "node-2", "k8s.daemonset.name": "alloy",
		"containers": "2", "label app.kubernetes.io/name": "alloy"}, // 两个容器：认不出镜像，靠标签
	{"k8s.pod.name": "operator-collector-1", "k8s.pod.uid": "u-op", "k8s.namespace.name": "observability", "k8s.node.name": "node-2", "k8s.deployment.name": "operator-collector",
		"containers": "2", "label app.kubernetes.io/component": "opentelemetry-collector"},
}

// 经客户自己的采集器转来、没带 Pod 信息的：不记到那个采集器头上，版本也不用它的镜像标签
func TestForwarded_NotPlacedOnTheCollector(t *testing.T) {
	withPods(t, forwardingPods...)
	for _, pod := range []string{"gateway-collector-1", "alloy-x", "operator-collector-1"} {
		got := sentBy(t, pod, map[string]string{"service.name": "checkout"})
		if want := map[string]string{"service.name": "checkout", "cluster.name": "cluster-1", "k8s.cluster.name": "cluster-1"}; !maps.Equal(got, want) {
			t.Errorf("%s 转来的：%v", pod, got)
		}
	}
}

// 应用自己带着的那几项照原样；采集器给它补过 Pod 名的，按 Pod 名认
func TestForwarded_KeepsWhatTheAppSaid(t *testing.T) {
	withPods(t, forwardingPods...)
	got := sentBy(t, "gateway-collector-1", map[string]string{"service.name": "checkout", "k8s.namespace.name": "shop", "k8s.deployment.name": "checkout", "container.image.name": "shop/checkout"})
	if got["k8s.namespace.name"] != "shop" || got["k8s.deployment.name"] != "checkout" || got["container.image.name"] != "shop/checkout" || got["k8s.pod.name"] != "" || got["k8s.node.name"] != "" {
		t.Errorf("自己带着命名空间与工作负载的：%v", got)
	}
	got = sentBy(t, "gateway-collector-1", map[string]string{"service.name": "cart", "k8s.namespace.name": "shop", "k8s.pod.name": "cart-1"})
	if got["k8s.deployment.name"] != "cart" || got["k8s.pod.uid"] != "u-cart" || got["service.version"] != "1.2.3" {
		t.Errorf("带着 Pod 名的：%v", got)
	}
}

// 应用直接送来的照旧按连接认；中间用的属性、只为了认才读的镜像名不留下
func TestForwarded_DirectStaysPlaced(t *testing.T) {
	withPods(t, forwardingPods...)
	got := sentBy(t, "cart-1", map[string]string{"service.name": "cart"})
	want := map[string]string{"service.name": "cart", "service.version": "1.2.3", "container.image.tag": "1.2.3", "cluster.name": "cluster-1", "k8s.cluster.name": "cluster-1",
		"k8s.pod.name": "cart-1", "k8s.pod.uid": "u-cart", "k8s.namespace.name": "shop", "k8s.node.name": "node-1", "k8s.deployment.name": "cart"}
	if !maps.Equal(got, want) {
		t.Errorf("得到 %v\n要   %v", got, want)
	}
}

func TestForwarderNames(t *testing.T) {
	image, label := regexp.MustCompile(forwarderImage), regexp.MustCompile(forwarderLabel)
	for _, name := range []string{"otel/opentelemetry-collector", "ghcr.io/open-telemetry/opentelemetry-collector-releases/opentelemetry-collector-k8s", "quay.io/signalfx/splunk-otel-collector",
		"public.ecr.aws/aws-observability/aws-otel-collector", "grafana/alloy", "alloy", "timberio/vector", "cr.fluentbit.io/fluent/fluent-bit", "example.com/platform/otelcol-custom"} {
		if !image.MatchString(name) {
			t.Errorf("%s 是采集器，没认出来", name)
		}
	}
	for _, name := range []string{"example.com/shop/checkout", "shop/vector-search", "example.com/alloy/pricing", "opentelemetry-collector-releases/app", "shop/collector"} {
		if image.MatchString(name) {
			t.Errorf("%s 是应用，当成了采集器", name)
		}
	}
	for name, want := range map[string]bool{"opentelemetry-collector": true, "otel-collector-gateway": true, "alloy": true, "vector": true, "vector-search": false, "checkout": false} {
		if label.MatchString(name) != want {
			t.Errorf("标签 %s：%v", name, !want)
		}
	}
}

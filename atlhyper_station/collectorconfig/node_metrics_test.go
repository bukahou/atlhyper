package collectorconfig

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_agent_v2/repository/ch/query"
)

// 节点指标原来由放在 ClickHouse 旁边的那一个采集器直接去抓，现在由每台机器上的采集器抓了推过来。
// 入库的样子不能变：查询按 net.host.name 与 instance 认机器，新旧两套也要能逐列对账。
//
// 测试里起不了采集器，下面按它的源码（contrib v0.151.0）走一遍两份生成的配置：
//   - prometheus 接收器给每个目标的资源属性：receiver/prometheusreceiver/internal/prom_to_otlp.go
//   - k8sattributes 认 Pod 的先后、补哪些属性：processor/k8sattributesprocessor/pod_association.go、processor.go

// scrapedResource prometheus 接收器按任务名与 instance 给的资源属性（instance 是机器名，没有端口）
func scrapedResource(job, instance string) map[string]string {
	return map[string]string{
		"service.name": job, "service.instance.id": instance, "server.address": instance, "server.port": "", "url.scheme": "http",
	}
}

// directScrape 直接去抓时，每条节点指标入库后的资源属性。
// k8s.* 前六个来自 K8s 的服务发现，后面的由 k8sattributes 按 Pod 名补
var directScrape = []string{
	"service.name", "service.instance.id", "server.address", "server.port", "url.scheme",
	"k8s.pod.name", "k8s.pod.uid", "k8s.container.name", "k8s.namespace.name", "k8s.node.name", "k8s.daemonset.name",
	"k8s.pod.start_time", "container.image.tag",
	"net.host.name", "cluster.name", "k8s.cluster.name", "service.version",
}

// pushedNodeMetric 一条节点指标从 node-exporter 到入库前：资源属性、数据点上的属性、Station 认不认得出它来自哪个 Pod
func pushedNodeMetric(t *testing.T, agent, station config) (resource, point map[string]string, podKnown bool) {
	t.Helper()
	job := agent.Receivers[receiverPrometheus].(prometheusReceiver).Config.ScrapeConfigs[0]
	labels := job.Static[0].Labels
	resource = scrapedResource(job.JobName, labels["instance"])
	point = map[string]string{}
	for name, value := range labels {
		if name != "instance" { // 它变成 service.instance.id，不留在数据点上
			point[name] = value
		}
	}
	for _, id := range agent.Service.Pipelines["metrics"].Processors {
		if p, ok := agent.Processors[id].(resourceProcessor); ok {
			applyResource(p, resource)
		}
	}
	for _, id := range station.Service.Pipelines["metrics"].Processors {
		switch p := station.Processors[id].(type) {
		case k8sAttributes:
			podKnown = attachDaemonPod(p, resource)
		case resourceProcessor:
			applyResource(p, resource)
		case transform:
			if id == processorBeforePodInfo || id == processorAfterPodInfo {
				for _, statement := range p.Metrics[0].Statements {
					if !resourceStatement(t, statement, resource) {
						t.Fatalf("不认识的语句，这里的模拟要跟着改：%s", statement)
					}
				}
			}
			if id == processorRestoreInstance {
				applyRestoreInstance(t, p, resource, point)
			}
		}
	}
	return resource, point, podKnown
}

func applyResource(p resourceProcessor, resource map[string]string) {
	for _, a := range p.Attributes {
		value := a.Value
		if a.FromAttribute != "" {
			from, ok := resource[a.FromAttribute]
			if !ok {
				continue
			}
			value = from
		}
		if _, exists := resource[a.Key]; !exists || a.Action == "upsert" {
			resource[a.Key] = value
		}
	}
}

// attachDaemonPod 按配置里的先后认 Pod，认出来了就补上它的属性。
// 连接的来源地址一直有（机器的地址），所以轮到「连接」那一条就停在那里；而用宿主机网络的 Pod 不按地址登记，认不出来
func attachDaemonPod(p k8sAttributes, resource map[string]string) (known bool) {
	for _, association := range p.PodAssociation {
		source := association.Sources[0]
		if source.From == "connection" {
			return false
		}
		if resource[source.Name] != "" {
			break
		}
	}
	for _, key := range p.Extract.Metadata {
		notDaemon := key == "k8s.deployment.name" || key == "k8s.statefulset.name"
		noImage := key == attributeImageTag && resource["k8s.container.name"] == ""
		if _, exists := resource[key]; !exists && !notDaemon && !noImage {
			resource[key] = "由 k8sattributes 补"
		}
	}
	return true
}

func applyRestoreInstance(t *testing.T, p transform, resource, point map[string]string) {
	t.Helper()
	want := transform{Metrics: []statementsGroup{
		{Context: "datapoint", Statements: []string{`set(attributes["instance"], resource.attributes["service.instance.id"]) where resource.attributes["service.instance.id"] != nil`}},
		{Context: "resource", Statements: []string{`set(attributes["net.host.name"], attributes["server.address"]) where attributes["service.name"] == "node-exporter"`}},
	}}
	if !slices.EqualFunc(p.Metrics, want.Metrics, func(a, b statementsGroup) bool {
		return a.Context == b.Context && slices.Equal(a.Statements, b.Statements)
	}) {
		t.Fatalf("补 instance 与 net.host.name 的语句变了，这里的模拟要跟着改：%+v", p.Metrics)
	}
	point["instance"] = resource["service.instance.id"]
	if resource["service.name"] == "node-exporter" {
		resource["net.host.name"] = resource["server.address"]
	}
}

func TestNodeMetrics_StoredTheSameAsDirectScrape(t *testing.T) {
	resource, point, podKnown := pushedNodeMetric(t, agentParams().layout(), sampleParams().layout())
	if !podKnown {
		t.Error("Station 认不出数据来自哪个 Pod")
	}

	got := slices.Sorted(maps.Keys(resource))
	want := slices.Sorted(slices.Values(directScrape))
	if !slices.Equal(got, want) {
		t.Errorf("资源属性的键：\n得到 %q\n要   %q", got, want)
	}
	for key, value := range map[string]string{"service.name": "node-exporter", "net.host.name": "node-1", "service.instance.id": "node-1", "k8s.node.name": "node-1"} {
		if resource[key] != value {
			t.Errorf("资源属性 %s = %q，要 %q", key, resource[key], value)
		}
	}
	if want := map[string]string{"instance": "node-1", "nodename": "node-1"}; !maps.Equal(point, want) {
		t.Errorf("采集时给每个数据点加的属性 %v，要 %v", point, want)
	}
}

// 对照：Agent 不写自己是哪个 Pod 时要看得出来
func TestNodeMetrics_NeedsOwnPod(t *testing.T) {
	agent := agentParams().layout()
	agent.Processors[processorOwnPod] = resourceProcessor{}
	resource, _, podKnown := pushedNodeMetric(t, agent, sampleParams().layout())
	if podKnown || resource["service.version"] != "" {
		t.Errorf("没有看出来：%v", resource)
	}
}

// kept 一条序列过一遍抓取之后的规则，留不留（Prometheus 的规则：标签用分号连起来，整个对得上才算）
func kept(rules []relabelRule, series map[string]string) bool {
	for _, rule := range rules {
		var values []string
		for _, label := range rule.SourceLabels {
			values = append(values, series[label])
		}
		matched := regexp.MustCompile("^(?:" + rule.Regex + ")$").MatchString(strings.Join(values, ";"))
		if (rule.Action == "drop" && matched) || (rule.Action == "keep" && !matched) {
			return false
		}
	}
	return true
}

func TestNodeMetrics_DroppedAndKept(t *testing.T) {
	rules := agentParams().layout().Receivers[receiverPrometheus].(prometheusReceiver).Config.ScrapeConfigs[0].MetricRelabel
	for _, tc := range []struct {
		metric, device string
		want           bool
	}{
		{"node_network_receive_bytes_total", "enp5s0", true},
		{"node_network_receive_bytes_total", "lxc0a1b2c", false},
		{"node_network_receive_bytes_total", "cilium_host", false},
		{"node_network_receive_bytes_total", "veth12ab", false},
		{"node_network_receive_bytes_total", "lo", false},
		{"node_network_receive_bytes_total", "wlo1", true}, // 名字里带 lo 的物理网卡
		{"node_disk_read_bytes_total", "nvme0n1", true},
		{"node_disk_read_bytes_total", "nbd0", false},
		{"node_filesystem_size_bytes", "/dev/nbd0", true}, // 只丢磁盘读写的
		{"node_scrape_collector_success", "", false},
		{"go_goroutines", "", false},
	} {
		if got := kept(rules, map[string]string{labelMetricName: tc.metric, "device": tc.device}); got != tc.want {
			t.Errorf("%s{device=%q} 留下 = %v，要 %v", tc.metric, tc.device, got, tc.want)
		}
	}
	for _, metric := range query.NodeExporterMetrics {
		if !kept(rules, map[string]string{labelMetricName: metric}) {
			t.Errorf("查询要的 %s 被丢了", metric)
		}
	}
}

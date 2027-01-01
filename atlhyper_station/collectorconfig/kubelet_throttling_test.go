package collectorconfig

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"AtlHyper/common/metricnames"
)

const runID = "3f1c9a0b7d5e4c2a8f6b1d0e9c7a5b3f3f1c9a0b7d5e4c2a8f6b1d0e9c7a5b3f"

// cadvisorSeries 一台机器的 kubelet 在 /metrics/cadvisor 上报的（只列几条有代表性的）。
// 标签照 kubelet 的写法（pkg/kubelet/server/server.go 的 containerPrometheusLabelsFunc）：Pod 一级与沙箱的 container 是空的
func cadvisorSeries() (series []map[string]string) {
	pod := map[string]string{"namespace": "shop", "pod": "checkout-0", "id": "/kubepods.slice/kubepods-pod0c0.slice"}
	app := map[string]string{"namespace": "shop", "pod": "checkout-0", "container": "app", "image": "shop/checkout:1.2.3", "name": runID,
		"id": "/kubepods.slice/kubepods-pod0c0.slice/cri-containerd-" + runID + ".scope"}
	for _, labels := range []map[string]string{pod, app} {
		for _, name := range []string{"container_cpu_cfs_periods_total", "container_cpu_cfs_throttled_periods_total", "container_cpu_cfs_throttled_seconds_total",
			"container_cpu_usage_seconds_total", "container_memory_working_set_bytes"} {
			one := maps.Clone(labels)
			one[labelMetricName] = name
			series = append(series, one)
		}
	}
	return series
}

// 有容器名的才要，一个容器三条；名字、单位、属性与官方采集容器的接收器（docker_stats）一样，
// 命名空间、Pod、容器在资源属性上（与 kubeletstats 的一样），数据点上只有这一次运行的编号；经过 Station 时不变
func TestKubeletThrottling_StoredTheWayQueriesRead(t *testing.T) {
	agent := kubeletParams().layout()
	job := agent.Receivers[receiverKubeletThrottling].(prometheusReceiver).Config.ScrapeConfigs[0]
	resource := scrapedResource(job.JobName, "192.0.2.10:10250")
	points := []flowPoint{{name: "up", resource: resource}}
	for _, series := range cadvisorSeries() {
		if kept(job.MetricRelabel, series) {
			labels := maps.Clone(series)
			delete(labels, labelMetricName)
			points = append(points, flowPoint{name: series[labelMetricName], resource: resource, attrs: labels})
		}
	}
	stored := runPipeline(t, sampleParams().layout(), "metrics", runPipeline(t, agent, "metrics/kubelet_throttling", points))
	var got []string
	for _, p := range stored {
		got = append(got, p.name)
		if want := map[string]string{"k8s.node.name": "node-1", "k8s.namespace.name": "shop", "k8s.pod.name": "checkout-0", "k8s.container.name": "app",
			"k8s.pod.uid":  "00000000-0000-0000-0000-0000000000c0", // 这一项由 Station 按 Pod 名补，与 kubeletstats 自己带的一样
			"cluster.name": "cluster-1", "k8s.cluster.name": "cluster-1"}; !maps.Equal(p.resource, want) {
			t.Errorf("%s 的资源属性 %v", p.name, p.resource)
		}
		if !maps.Equal(p.attrs, map[string]string{metricnames.KubeletAttrContainerID: runID}) {
			t.Errorf("%s 的数据点属性 %v", p.name, p.attrs)
		}
	}
	want := []string{metricnames.KubeletThrottlePeriods, metricnames.KubeletThrottledPeriods, metricnames.KubeletThrottledTime}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("入库的 %v，要 %v", got, want)
	}
}

// 秒换成纳秒（docker_stats 的单位），别的不换
func TestKubeletThrottling_TimeIsInNanoseconds(t *testing.T) {
	tr := kubeletParams().layout().Processors[processorThrottlingNames].(transform)
	var scaled []string
	for _, group := range tr.Metrics {
		for _, statement := range group.Statements {
			if strings.HasPrefix(statement, "scale_metric(") {
				scaled = append(scaled, group.Context+" "+statement)
			}
		}
	}
	if want := []string{`metric scale_metric(1000000000.0, "ns") where name == "` + metricnames.KubeletThrottledTime + `"`}; !slices.Equal(scaled, want) {
		t.Errorf("换算的是 %q，要 %q", scaled, want)
	}
}

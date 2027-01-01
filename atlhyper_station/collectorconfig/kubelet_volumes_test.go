package collectorconfig

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"AtlHyper/common/metricnames"
)

// 存储卷的用量从 kubelet 自己的 /metrics 到入库。
//
// 测试里起不了采集器，下面按它的源码（contrib v0.151.0）把生成的配置走一遍（管道里的各个处理见 flow_test.go）：
//   - prometheus 接收器：一个目标的全部序列放在同一个资源下，标签是数据点的属性；自己另外加上 up、scrape_* 几个；
//     上一次有、这一次没有的序列补一个标着「没有读数」的点（receiver/prometheusreceiver/internal）

// kubeletSeries 一台机器的 kubelet 报的（只列几条有代表性的）
func kubeletSeries() (series []map[string]string) {
	for _, claim := range []string{"shop/db-data", "shop/uploads", "billing/ledger-0"} {
		ns, pvc, _ := strings.Cut(claim, "/")
		for _, metric := range []string{"available_bytes", "capacity_bytes", "used_bytes", "inodes"} {
			series = append(series, map[string]string{labelMetricName: "kubelet_volume_stats_" + metric, "namespace": ns, "persistentvolumeclaim": pvc})
		}
	}
	return append(series,
		map[string]string{labelMetricName: "kubelet_running_pods"},
		map[string]string{labelMetricName: "volume_manager_total_volumes", "plugin_name": "kubernetes.io/csi"})
}

// scrapedVolumes 一次抓取之后、进管道之前的数据点；nodeKnown 说的是抓取这一步自己写不写机器名（按机器发现目标时会写）
func scrapedVolumes(c config, nodeKnown bool) []flowPoint {
	job := c.Receivers[receiverKubeletVolumes].(prometheusReceiver).Config.ScrapeConfigs[0]
	resource := scrapedResource(job.JobName, "192.0.2.10:10250")
	if nodeKnown {
		resource["k8s.node.name"] = "node-1"
	}
	points := []flowPoint{{name: "up", resource: resource}, {name: "scrape_duration_seconds", resource: resource}}
	for _, series := range kubeletSeries() {
		if kept(job.MetricRelabel, series) {
			labels := maps.Clone(series)
			delete(labels, labelMetricName)
			points = append(points, flowPoint{name: series[labelMetricName], resource: resource, attrs: labels})
		}
	}
	gone := map[string]string{"namespace": "shop", "persistentvolumeclaim": "moved-away"} // 刚换到别的机器上去的卷
	return append(points, flowPoint{name: "kubelet_volume_stats_capacity_bytes", resource: resource, attrs: gone, noValue: true})
}

// 每个 PVC 正好两条：名字与资源属性的键都是容量查询认的那几个；别的卷、别的指标一条都不进库
func TestKubeletVolumes_StoredTheWayQueriesRead(t *testing.T) {
	var got []string
	station := sampleParams().layout()
	for _, p := range runPipeline(t, station, "metrics/kubelet_volumes", scrapedVolumes(station, true)) {
		got = append(got, p.name+" "+p.resource[metricnames.KubeletAttrNamespace]+"/"+p.resource[metricnames.KubeletAttrPVC])
		if keys := slices.Sorted(maps.Keys(p.resource)); !slices.Contains(keys, "cluster.name") || p.resource["k8s.node.name"] != "node-1" || p.resource["service.name"] != "" {
			t.Errorf("%s 的资源属性 %v", p.name, p.resource)
		}
		if len(p.attrs) > 0 {
			t.Errorf("%s 上还留着 %v", p.name, p.attrs)
		}
	}
	var want []string
	for _, metric := range []string{metricnames.KubeletVolumeAvailable, metricnames.KubeletVolumeCapacity} {
		for _, claim := range []string{"shop/db-data", "shop/uploads", "billing/ledger-0"} {
			want = append(want, metric+" "+claim)
		}
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("入库的：\n%s\n要：\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// 要的权限只到 kubelet 的 /metrics：⛔ 不许改成要 nodes/proxy 的写法（那等于能进任何 Pod）
func TestKubeletVolumes_NeedsOnlyMetrics(t *testing.T) {
	c := sampleParams().layout()
	job := c.Receivers[receiverKubeletVolumes].(prometheusReceiver).Config.ScrapeConfigs[0]
	if len(job.Discovery) != 1 || job.Discovery[0].Role != "node" || len(job.Relabel) != 0 {
		t.Errorf("要直接去各台机器的 kubelet 抓，用默认的路径 /metrics：%+v", job)
	}
	got := map[string]string{}
	leaves("", renderTree(t, sampleParams()), got)
	for path := range got {
		if strings.Contains(path, "extra_metadata_labels") {
			t.Errorf("%s 要调 kubelet 的 /pods，在没有细粒度授权的版本上要 nodes/proxy", path)
		}
	}
}

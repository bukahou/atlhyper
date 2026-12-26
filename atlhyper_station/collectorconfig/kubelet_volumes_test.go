package collectorconfig

import (
	"maps"
	"regexp"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_agent_v2/repository/ch/query"
)

// 存储卷的用量从 kubelet 自己的 /metrics 到入库。
//
// 测试里起不了采集器，下面按它的源码（contrib v0.151.0）把生成的配置走一遍：
//   - prometheus 接收器：一个目标的全部序列放在同一个资源下，标签是数据点的属性；自己另外加上 up、scrape_* 几个；
//     上一次有、这一次没有的序列补一个标着「没有读数」的点（receiver/prometheusreceiver/internal）
//   - groupbyattrs：把数据点上的几个属性挪到资源上，按它们的值分成几个资源（processor/groupbyattrsprocessor/processor.go）

// volumePoint 一个数据点：指标名、资源属性、自己的属性
type volumePoint struct {
	name            string
	resource, attrs map[string]string
	noValue         bool // FLAG_NO_RECORDED_VALUE
}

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

// storedVolumes 一次抓取之后入库的数据点
func storedVolumes(t *testing.T, station config) []volumePoint {
	t.Helper()
	job := station.Receivers[receiverKubeletVolumes].(prometheusReceiver).Config.ScrapeConfigs[0]
	resource := scrapedResource(job.JobName, "192.0.2.10:10250")
	resource["k8s.node.name"] = "node-1"
	point := func(name string, labels map[string]string, noValue bool) volumePoint {
		attrs := maps.Clone(labels)
		delete(attrs, labelMetricName)
		return volumePoint{name: name, resource: resource, attrs: attrs, noValue: noValue}
	}
	points := []volumePoint{point("up", nil, false), point("scrape_duration_seconds", nil, false)}
	for _, series := range kubeletSeries() {
		if kept(job.MetricRelabel, series) {
			points = append(points, point(series[labelMetricName], series, false))
		}
	}
	gone := map[string]string{"namespace": "shop", "persistentvolumeclaim": "moved-away"} // 刚换到别的机器上去的卷
	points = append(points, point("kubelet_volume_stats_capacity_bytes", gone, true))

	for _, id := range station.Service.Pipelines["metrics/kubelet_volumes"].Processors {
		switch p := station.Processors[id].(type) {
		case metricFilter:
			points = slices.DeleteFunc(points, func(point volumePoint) bool { return dropped(t, p, point) })
		case transform:
			for i := range points {
				points[i] = transformed(t, p, points[i])
			}
		case groupByAttributes:
			for i := range points {
				points[i].resource = maps.Clone(points[i].resource)
				for _, key := range p.Keys {
					if value, ok := points[i].attrs[key]; ok {
						points[i].resource[key] = value
						delete(points[i].attrs, key)
					}
				}
			}
		case resourceProcessor:
			for i := range points {
				applyResource(p, points[i].resource)
			}
		}
	}
	return points
}

var (
	notNamed   = regexp.MustCompile(`metric\.name != "([^"]+)"`)
	copyAttr   = regexp.MustCompile(`^set\(attributes\["([^"]+)"\], attributes\["([^"]+)"\]\)$`)
	deleteAttr = regexp.MustCompile(`^delete_key\(attributes, "([^"]+)"\)$`)
	rename     = regexp.MustCompile(`^set\(name, "([^"]+)"\) where name == "([^"]+)"$`)
	keepKeys   = regexp.MustCompile(`^keep_keys\(attributes, \["([^"]+)"\]\)$`)
)

func dropped(t *testing.T, f metricFilter, p volumePoint) bool {
	t.Helper()
	for _, condition := range f.Conditions {
		if names := notNamed.FindAllStringSubmatch(condition, -1); names != nil {
			if !slices.ContainsFunc(names, func(m []string) bool { return m[1] == p.name }) {
				return true
			}
		} else if condition != "datapoint.flags == FLAG_NO_RECORDED_VALUE" {
			t.Fatalf("不认识的条件，这里的模拟要跟着改：%s", condition)
		} else if p.noValue {
			return true
		}
	}
	return false
}

func transformed(t *testing.T, tr transform, p volumePoint) volumePoint {
	t.Helper()
	p.attrs, p.resource = maps.Clone(p.attrs), maps.Clone(p.resource)
	for _, group := range tr.Metrics {
		for _, statement := range group.Statements {
			if m := copyAttr.FindStringSubmatch(statement); m != nil && group.Context == "datapoint" {
				if value, ok := p.attrs[m[2]]; ok {
					p.attrs[m[1]] = value
				}
			} else if m := deleteAttr.FindStringSubmatch(statement); m != nil && group.Context == "datapoint" {
				delete(p.attrs, m[1])
			} else if m := rename.FindStringSubmatch(statement); m != nil && group.Context == "metric" {
				if p.name == m[2] {
					p.name = m[1]
				}
			} else if m := keepKeys.FindStringSubmatch(statement); m != nil && group.Context == "resource" {
				maps.DeleteFunc(p.resource, func(key, _ string) bool { return key != m[1] })
			} else {
				t.Fatalf("不认识的语句，这里的模拟要跟着改（%s）：%s", group.Context, statement)
			}
		}
	}
	return p
}

// 每个 PVC 正好两条：名字与资源属性的键都是容量查询认的那几个；别的卷、别的指标一条都不进库
func TestKubeletVolumes_StoredTheWayQueriesRead(t *testing.T) {
	var got []string
	for _, p := range storedVolumes(t, sampleParams().layout()) {
		got = append(got, p.name+" "+p.resource[query.KubeletAttrNamespace]+"/"+p.resource[query.KubeletAttrPVC])
		if keys := slices.Sorted(maps.Keys(p.resource)); !slices.Contains(keys, "cluster.name") || p.resource["k8s.node.name"] != "node-1" || p.resource["service.name"] != "" {
			t.Errorf("%s 的资源属性 %v", p.name, p.resource)
		}
		if len(p.attrs) > 0 {
			t.Errorf("%s 上还留着 %v", p.name, p.attrs)
		}
	}
	var want []string
	for _, metric := range []string{query.KubeletVolumeAvailable, query.KubeletVolumeCapacity} {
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

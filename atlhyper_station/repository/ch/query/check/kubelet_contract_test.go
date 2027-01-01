package check

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"AtlHyper/atlhyper_station/model"
	"AtlHyper/atlhyper_station/repository/ch/query/querytest"
	"AtlHyper/atlhyper_station/testutil/mock"
	"AtlHyper/common/logger/loggertest"
	"AtlHyper/common/metricnames"
	"AtlHyper/model/cluster"
)

func podWith(phase string, volumes ...cluster.VolumeSpec) cluster.Pod {
	return cluster.Pod{
		Summary: cluster.PodSummary{Namespace: "shop", Name: "db-0"},
		Status:  cluster.PodStatus{Phase: phase},
		Volumes: volumes,
	}
}

// 存储卷的用量一条都没有时，先看集群里有没有 kubelet 该报的：一个 PVC 都没挂着、或者挂着的全是本机目录，就没有可采的，不提示
func TestVerifyKubeletStatsCollected_Volumes(t *testing.T) {
	claim := func(name string) cluster.VolumeSpec {
		return cluster.VolumeSpec{Name: "data", Type: "PVC", Source: name}
	}
	volume := func(source, claim string) cluster.PersistentVolume {
		return cluster.PersistentVolume{VolumeSourceType: source, ClaimRefNS: "shop", ClaimRefName: claim}
	}
	usage := [][]any{{metricnames.KubeletContainerCPU}, {metricnames.KubeletContainerMemory}, {metricnames.KubeletPodCPU}, {metricnames.KubeletPodMemory}}
	volumes := [][]any{{metricnames.KubeletVolumeAvailable}, {metricnames.KubeletVolumeCapacity}}
	for _, tc := range []struct {
		name    string
		rows    [][]any
		pods    []cluster.Pod
		podsErr error
		pvs     []cluster.PersistentVolume
		want    []string // 提示里要有的；空的 = 不提示
	}{
		{"都采到了", append(usage, volumes...), []cluster.Pod{podWith("Running", claim("db-data"))}, nil, nil, nil},
		{"没有 Pod 挂 PVC", usage, []cluster.Pod{podWith("Running", cluster.VolumeSpec{Name: "tmp", Type: "EmptyDir"})}, nil, nil, nil},
		{"挂着 PVC 的 Pod 没在运行", usage, []cluster.Pod{podWith("Pending", claim("db-data"))}, nil, nil, nil},
		{"挂着的是本机目录", usage, []cluster.Pod{podWith("Running", claim("db-data"))}, nil, []cluster.PersistentVolume{volume("HostPath", "db-data")}, nil},
		{"挂着 PVC，一条都没有", usage, []cluster.Pod{podWith("Running", claim("db-data"))}, nil, []cluster.PersistentVolume{volume("CSI", "db-data")},
			[]string{metricnames.KubeletVolumeAvailable, metricnames.KubeletVolumeCapacity, "nodes/metrics"}},
		{"有一个不是本机目录", usage, []cluster.Pod{podWith("Running", claim("cache"), claim("db-data"))}, nil,
			[]cluster.PersistentVolume{volume("HostPath", "cache"), volume("CSI", "db-data")}, []string{metricnames.KubeletVolumeCapacity}},
		{"读不到 Pod，说不出该不该有", usage, nil, errors.New("没有权限"), nil, []string{"没有权限"}},
		{"Pod 与容器的没采到", volumes, nil, nil, nil, []string{metricnames.KubeletContainerCPU, metricnames.KubeletPodMemory, "每台节点", "kubeletstats", "nodes/stats"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, printed := loggertest.CaptureExport(t)
			objects := ContractObjects{
				Pods: &mock.PodRepository{ListFn: func(context.Context, string, model.ListOptions) ([]cluster.Pod, error) { return tc.pods, tc.podsErr }},
				Volumes: &mock.PersistentVolumeRepository{ListFn: func(context.Context, model.ListOptions) ([]cluster.PersistentVolume, error) {
					return tc.pvs, nil
				}},
			}
			VerifyKubeletStatsCollected(context.Background(), &querytest.CannedRows{ByText: map[string][][]any{"SELECT DISTINCT MetricName": tc.rows}}, objects)
			var warned []string
			for _, line := range strings.Split(printed.String(), "\n") {
				if strings.Contains(line, "level=WARN") || strings.Contains(line, "level=ERROR") {
					warned = append(warned, line)
				}
			}
			if (len(warned) > 0) != (len(tc.want) > 0) {
				t.Fatalf("提示了：%q", warned)
			}
			for _, part := range tc.want {
				if !strings.Contains(strings.Join(warned, "\n"), part) {
					t.Errorf("提示里没有 %q：%q", part, warned)
				}
			}
		})
	}
}

// 自检要覆盖容量查询用到的，与 Pod 一级的两个指标（采集断了在「数据有多新」里看得到）
func TestKubeletStatsCollectedQuery_CoversWhatIsQueried(t *testing.T) {
	q := kubeletStatsCollectedQuery()
	for _, m := range append(slices.Clone(metricnames.KubeletStatsMetrics), metricnames.KubeletVolumeAvailable, metricnames.KubeletVolumeCapacity,
		metricnames.KubeletPodCPU, metricnames.KubeletPodMemory) {
		if !strings.Contains(q, "'"+m+"'") {
			t.Errorf("自检漏了 %s", m)
		}
	}
}

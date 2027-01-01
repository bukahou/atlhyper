package resources

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

func nodePod(name, phase, cpu, mem, cpuLimit, memLimit string) cluster.Pod {
	limits := map[string]string{}
	if cpuLimit != "" {
		limits["cpu"] = cpuLimit
	}
	if memLimit != "" {
		limits["memory"] = memLimit
	}
	return cluster.Pod{
		Summary:    cluster.PodSummary{Name: name, Namespace: "ns-a", NodeName: "node-a"},
		Status:     cluster.PodStatus{Phase: phase, CPUUsage: cpu, MemoryUsage: mem},
		Containers: []cluster.PodContainerDetail{{Name: "c", Limits: limits}},
	}
}

func nodePodNames(rows []model.NodePodRow) []string {
	out := []string{}
	for _, r := range rows {
		out = append(out, r.Name)
	}
	return out
}

func TestGetNodePods_SplitFinishedAndSort(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{
		nodePod("limited", "Running", "40m", "100Mi", "1000m", "200Mi"), // 4%、50%
		nodePod("nolimit", "Running", "63m", "300Mi", "", ""),           // 没上限
		nodePod("busy", "Running", "1500m", "50Mi", "2000m", "1Gi"),     // 75%、约 4.9%
		nodePod("zero", "Running", "0", "10Mi", "500m", "20Mi"),         // 0m、0%
		nodePod("noread", "Running", "", "", "100m", "64Mi"),            // 没读数
		nodePod("done-1", "Succeeded", "", "", "", ""),
		nodePod("done-2", "Failed", "", "", "", ""),
		{Summary: cluster.PodSummary{Name: "other-node", NodeName: "node-b"}, Status: cluster.PodStatus{Phase: "Running"}},
	}}
	q := NewK8sQuery(&querytest.MockStore{Snap: snap})
	cases := []struct {
		sort string
		want []string
	}{
		{model.NodePodSortMemory, []string{"nolimit", "limited", "busy", "zero", "noread"}},
		{model.NodePodSortMemoryPct, []string{"limited", "zero", "busy", "nolimit", "noread"}},
		{model.NodePodSortCPU, []string{"busy", "nolimit", "limited", "zero", "noread"}},
		{model.NodePodSortCPUPct, []string{"busy", "limited", "zero", "nolimit", "noread"}},
	}
	for _, c := range cases {
		got, err := q.GetNodePods(context.Background(), "c1", "node-a", c.sort)
		if err != nil || got == nil {
			t.Fatalf("%s：%v %v", c.sort, got, err)
		}
		if names := nodePodNames(got.Pods); len(names) != len(c.want) || func() bool {
			for i := range names {
				if names[i] != c.want[i] {
					return true
				}
			}
			return false
		}() {
			t.Errorf("按 %s 从高到低、没有值的在最后：%v，要 %v", c.sort, names, c.want)
		}
		if got.Sort != c.sort {
			t.Errorf("回写排序键：%q", got.Sort)
		}
		if fin := nodePodNames(got.Finished); len(fin) != 2 {
			t.Errorf("已结束的单独一组：%v", fin)
		}
	}
}

func TestGetNodePods_NoSnapshot(t *testing.T) {
	q := NewK8sQuery(&querytest.MockStore{})
	got, err := q.GetNodePods(context.Background(), "c1", "node-a", model.NodePodSortMemory)
	if err != nil || got != nil {
		t.Errorf("没有快照：(nil, nil)，得到 %v %v", got, err)
	}
}

func TestGetNodePods_EmptyListsNotNil(t *testing.T) {
	q := NewK8sQuery(&querytest.MockStore{Snap: &cluster.ClusterSnapshot{}})
	got, _ := q.GetNodePods(context.Background(), "c1", "node-a", model.NodePodSortMemory)
	if got == nil || got.Pods == nil || got.Finished == nil {
		t.Errorf("没有 Pod 时两组都是空数组：%+v", got)
	}
}

package query

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// snapStore 只给一份快照（其余方法沿用 mockStore 的空实现）
type snapStore struct {
	mockStore
	snap *cluster.ClusterSnapshot
}

func (s *snapStore) GetSnapshot(string) (*cluster.ClusterSnapshot, error) { return s.snap, nil }

func TestGetPods_SortByMemory(t *testing.T) {
	pod := func(name, mem string) cluster.Pod {
		return cluster.Pod{Summary: cluster.PodSummary{Name: name, NodeName: "node-a"}, Status: cluster.PodStatus{MemoryUsage: mem}}
	}
	q := NewK8sQuery(&snapStore{snap: &cluster.ClusterSnapshot{Pods: []cluster.Pod{pod("small", "102400Ki"), pod("big", "2097152Ki"), pod("none", ""), pod("mid", "524288Ki")}}})
	got, err := q.GetPods(context.Background(), "c1", model.PodQueryOpts{NodeName: "node-a", SortBy: model.PodSortMemory})
	if err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, p := range got {
		names = append(names, p.Summary.Name)
	}
	if len(names) != 4 || names[0] != "big" || names[1] != "mid" || names[2] != "small" || names[3] != "none" {
		t.Errorf("按内存从高到低：%v", names)
	}
	// 查询层给原始的 K8s 数量（各处还要按它算占比），给人看的写法在转换层（convert.MemoryUsageText）
	if got[0].Status.MemoryUsage != "2097152Ki" {
		t.Errorf("用量照原样给出：%q", got[0].Status.MemoryUsage)
	}
}

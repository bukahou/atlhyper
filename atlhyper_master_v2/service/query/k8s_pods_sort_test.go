package query

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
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
	if got[0].Status.MemoryUsage != "2.00Gi" {
		t.Errorf("排序之后照样格式化：%q", got[0].Status.MemoryUsage)
	}
}

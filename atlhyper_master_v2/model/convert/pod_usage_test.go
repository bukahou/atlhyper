package convert

import (
	"testing"

	"AtlHyper/model_v3/cluster"
)

func TestPodUsage(t *testing.T) {
	limited := func(cpu, mem string) cluster.PodContainerDetail {
		return cluster.PodContainerDetail{Limits: map[string]string{"cpu": cpu, "memory": mem}}
	}
	p := &cluster.Pod{
		Containers: []cluster.PodContainerDetail{limited("500m", "256Mi"), limited("500m", "256Mi")},
		Status:     cluster.PodStatus{CPUUsage: "250m", MemoryUsage: "460Mi"},
	}
	u := podUsage(p)
	if u.CPULimitPct == nil || *u.CPULimitPct != 25 || u.MemoryLimitPct == nil || *u.MemoryLimitPct != 89.8 {
		t.Errorf("用量占上限：cpu=%v mem=%v", u.CPULimitPct, u.MemoryLimitPct)
	}

	p.Containers[1].Limits = map[string]string{"cpu": "500m"} // 有容器没设内存上限
	if u := podUsage(p); u.MemoryLimitPct != nil || u.CPULimitPct == nil {
		t.Errorf("有容器没设上限时为 null：%+v", u)
	}
	p.Status = cluster.PodStatus{}
	if u := podUsage(p); u.CPULimitPct != nil {
		t.Errorf("没有用量读数时为 null：%+v", u)
	}
}

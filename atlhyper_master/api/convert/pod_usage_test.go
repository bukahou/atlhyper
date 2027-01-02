package convert

import (
	"maps"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
)

func TestPodUsage(t *testing.T) {
	limited := func(cpu, mem string) cluster.PodContainerDetail {
		return cluster.PodContainerDetail{Limits: map[string]string{"cpu": cpu, "memory": mem}}
	}
	p := &cluster.Pod{
		Containers: []cluster.PodContainerDetail{limited("500m", "256Mi"), limited("500m", "256Mi")},
		Status:     cluster.PodStatus{CPUUsage: "250m", MemoryUsage: "460Mi"},
	}
	u := PodUsage(p)
	if u.CPULimitPct == nil || *u.CPULimitPct != 25 || u.MemoryLimitPct == nil || *u.MemoryLimitPct != 89.8 {
		t.Errorf("用量占上限：cpu=%v mem=%v", u.CPULimitPct, u.MemoryLimitPct)
	}

	p.Containers[1].Limits = map[string]string{"cpu": "500m"} // 有容器没设内存上限
	if u := PodUsage(p); u.MemoryLimitPct != nil || u.CPULimitPct == nil {
		t.Errorf("有容器没设上限时为 null：%+v", u)
	}
	p.Status = cluster.PodStatus{}
	if u := PodUsage(p); u.CPULimitPct != nil {
		t.Errorf("没有用量读数时为 null：%+v", u)
	}
}

// 颜色的界线与页面原来自己算的一样：75% 起黄、90% 起红；配额 90% 起黄、满了红
func TestUsageTones(t *testing.T) {
	for pct, want := range map[float64]model.Tone{0: "", 74.9: "", 75: model.ToneWarn, 89.9: model.ToneWarn, 90: model.ToneCrit, 130: model.ToneCrit} {
		if got := podMemoryTone(pct); got != want {
			t.Errorf("Pod 内存 %v%%：%q，want %q", pct, got, want)
		}
	}
	usage, _ := quotaUsage(map[string]string{"pods": "100", "count/a": "100", "count/b": "100", "count/c": "100", "count/d": "?"}, map[string]string{"pods": "100", "count/a": "90", "count/b": "89", "count/d": "1"})
	got := map[string]model.Tone{}
	for _, u := range usage {
		got[u.Resource] = u.Tone
	}
	if want := (map[string]model.Tone{"pods": model.ToneCrit, "count/a": model.ToneWarn, "count/b": "", "count/c": "", "count/d": ""}); !maps.Equal(got, want) {
		t.Errorf("配额各项 %v，want %v", got, want)
	}
}

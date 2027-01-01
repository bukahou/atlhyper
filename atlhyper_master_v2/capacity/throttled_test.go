package capacity

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

// throttledFor 最近一天里被限过的时间段合起来 minutes 分钟、占 pct%（每段 100 毫秒）
func throttledFor(minutes, pct float64) *metrics.ContainerThrottling {
	throttled := minutes * 600
	return &metrics.ContainerThrottling{ThrottledPeriods: throttled, Periods: throttled / pct * 100}
}

// CPU 平均用得不多、却一直被限：30 秒一次的平均看不出来，要说是上限偏低，建议调高上限、写明被限了多少
func TestRightsize_ThrottledMeansLimitTooLow(t *testing.T) {
	const week = "2026-11-24T00:00:00Z"
	rows := func(first, second *metrics.ContainerThrottling) []metrics.ContainerUsage {
		a := use("shop", "catalog-7d9f-aaaaa", "app", 0.15, 850, week) // 申请 200m、上限 1 核；内存 850 / 1024 MiB，合适
		b := use("shop", "catalog-7d9f-bbbbb", "app", 0.15, 850, week)
		a.Throttling, b.Throttling = first, second
		return []metrics.ContainerUsage{a, b}
	}
	item := func(usage []metrics.ContainerUsage) *model.RightsizingItem {
		got := rightsize(indexWorkloads(rightsizeSnapshot()), usage, model.DefaultCapacityParams(), func(string) bool { return true })
		for i := range got.Items {
			if got.Items[i].Workload.Name == "catalog" {
				return &got.Items[i]
			}
		}
		return nil
	}

	it := item(rows(throttledFor(30, 10), throttledFor(120, 40))) // 看被限得最多的那个 Pod
	if it == nil || it.Verdict != model.RightsizeTight || it.Suggestion == nil {
		t.Fatalf("要列出来、说上限偏低：%+v", it)
	}
	sg := it.Suggestion
	if sg.Code != model.SuggestRaiseLimit || sg.Resource != "cpu" || *sg.From != 1 || sg.To != 1.5 || sg.ThrottledPct == nil || *sg.ThrottledPct != 40 || !it.Planable {
		t.Errorf("上限从 1 核调到 1.5 核、写明 40%%：%+v", sg)
	}
	if cpu := it.Containers[0].CPU; cpu.ThrottledPct == nil || *cpu.ThrottledPct != 40 || cpu.Verdict != model.RightsizeTight {
		t.Errorf("容器那一行也要带：%+v", cpu)
	}

	for name, usage := range map[string][]metrics.ContainerUsage{
		"占得不多": rows(throttledFor(120, 10), nil),
		"占得多、合起来没几分钟（只在启动时）": rows(throttledFor(3, 90), nil),
		"旧版 Station 不带":      rows(nil, nil),
	} {
		if it := item(usage); it != nil {
			t.Errorf("%s：不该列出来：%+v", name, it)
		}
	}
	if u := item(rows(nil, throttledFor(120, 40))); u == nil || u.Containers[0].Memory.ThrottledPct != nil {
		t.Errorf("内存没有被限流这回事：%+v", u)
	}
}

// 内存也顶着上限时仍先说内存（会被终止），CPU 被限在后
func TestRightsize_MemoryBeforeThrottled(t *testing.T) {
	u := use("shop", "catalog-7d9f-aaaaa", "app", 0.15, 1000, "2026-11-24T00:00:00Z")
	u.Throttling = throttledFor(120, 40)
	got := rightsize(indexWorkloads(rightsizeSnapshot()), []metrics.ContainerUsage{u}, model.DefaultCapacityParams(), func(string) bool { return true })
	if sg := got.Items[0].Suggestion; sg.Resource != "memory" || sg.ThrottledPct != nil {
		t.Errorf("得到 %+v", sg)
	}
}

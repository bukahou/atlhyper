package capacity

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/metrics"
)

// hoursOf 几段整点小时（每段 [from, to) 用 RFC 3339 写）
func hoursOf(spans ...[2]string) []metrics.HourSpan {
	out := []metrics.HourSpan{}
	for _, s := range spans {
		out = append(out, metrics.HourSpan{From: s[0], To: s[1]})
	}
	return out
}

// sampledRow 一个 Pod 的一行，CPU、内存有读数的小时分别给
func sampledRow(pod string, cpuP95, memMiB float64, first, last string, cpu, mem []metrics.HourSpan) metrics.ContainerUsage {
	u := use("shop", pod, "app", cpuP95, memMiB, first)
	u.LastAt = last
	u.Sampled = &metrics.UsageSampled{CPU: cpu, Memory: mem}
	return u
}

func rightsizeCatalog(t *testing.T, usage []metrics.ContainerUsage) model.RightsizingItem {
	t.Helper()
	got := rightsize(indexWorkloads(rightsizeSnapshot()), usage, model.DefaultCapacityParams(), func(string) bool { return true })
	return itemOf(t, got, "catalog")
}

const (
	day0 = "2026-11-26T00:00:00Z"
	day5 = "2026-12-01T00:00:00Z"
)

var (
	firstHour = [2]string{day0, "2026-11-26T01:00:00Z"}
	lastHour  = [2]string{day5, "2026-12-01T01:00:00Z"}
	allHours  = [2]string{day0, "2026-12-01T01:00:00Z"}
)

// 两个 Pod 只有一条用量记录，首尾跨 120 小时、中间只有首末两个小时有读数 ⇒ 不给调低申请（只给估算、不能生成方案）
func TestRightsize_LowerNeedsContinuousSamples(t *testing.T) {
	sparse := hoursOf(firstHour, lastHour)
	catalog := rightsizeCatalog(t, []metrics.ContainerUsage{sampledRow("catalog-7d9f-aaaaa", 0.15, 300, day0, day5, sparse, sparse)})
	if catalog.Suggestion != nil || catalog.Planable {
		t.Fatalf("证明不了中间一直有读数，不给调低：%+v", catalog.Suggestion)
	}
	h := catalog.LowerHeld
	if h == nil || h.Resource != "memory" || h.Reason != model.RightsizingHeldShort || h.CoverageHours != 2 || h.Estimate == nil || h.Estimate.To != 448*mi {
		t.Fatalf("原因与估算：%+v", h)
	}
	if catalog.DataHours != 120 {
		t.Fatalf("首尾跨度照旧：%v", catalog.DataHours)
	}
}

// 有读数的小时够 24 个、但中间断了：前 30 小时 + 最后一小时 ⇒ 原因写中间的空当（121 小时里只有 31 小时有读数，要 95%）
func TestRightsize_LowerHeldOnGaps(t *testing.T) {
	gappy := hoursOf([2]string{day0, "2026-11-27T06:00:00Z"}, lastHour)
	catalog := rightsizeCatalog(t, []metrics.ContainerUsage{
		sampledRow("catalog-7d9f-aaaaa", 0.15, 300, day0, day5, gappy, gappy),
		sampledRow("catalog-7d9f-bbbbb", 0.15, 300, day0, day5, gappy, gappy),
	})
	h := catalog.LowerHeld
	if catalog.Suggestion != nil || h == nil || h.Reason != model.RightsizingHeldGaps || h.CoverageHours != 30 || h.SpanHours != 120 || h.NeedPct != 95 {
		t.Fatalf("中间有空当：%+v %+v", catalog.Suggestion, h)
	}
}

// 阳性对照：现在的两个 Pod 中间每个小时都有读数 ⇒ 照旧给调低（448 MiB）
func TestRightsize_LowerWithEveryHourSampled(t *testing.T) {
	full := hoursOf(allHours)
	catalog := rightsizeCatalog(t, []metrics.ContainerUsage{
		sampledRow("catalog-7d9f-aaaaa", 0.15, 300, day0, day5, full, full),
		sampledRow("catalog-7d9f-bbbbb", 0.15, 300, day0, day5, full, full),
	})
	if catalog.Suggestion == nil || catalog.Suggestion.Code != model.SuggestLowerRequest || catalog.Suggestion.To != 448*mi || catalog.LowerHeld != nil {
		t.Fatalf("%+v %+v", catalog.Suggestion, catalog.LowerHeld)
	}
}

// 只有 CPU 覆盖全程、内存只有首末 ⇒ 内存不给调低，CPU 照给（两项各算各的）
func TestRightsize_LowerPerResource(t *testing.T) {
	full, sparse := hoursOf(allHours), hoursOf(firstHour, lastHour)
	catalog := rightsizeCatalog(t, []metrics.ContainerUsage{
		sampledRow("catalog-7d9f-aaaaa", 0.05, 300, day0, day5, full, sparse),
		sampledRow("catalog-7d9f-bbbbb", 0.05, 300, day0, day5, full, sparse),
	})
	if catalog.Suggestion == nil || catalog.Suggestion.Resource != "cpu" || catalog.Suggestion.Code != model.SuggestLowerRequest {
		t.Fatalf("CPU 覆盖全程照给：%+v", catalog.Suggestion)
	}
	if h := catalog.LowerHeld; h == nil || h.Resource != "memory" || h.Estimate == nil {
		t.Fatalf("内存不给：%+v", h)
	}
}

// 旧版 Agent（没带按小时的样本情况）⇒ 调低按没证明处理（只给估算）；调高照旧
func TestRightsize_OldAgentLowerUnproven(t *testing.T) {
	old := func(u metrics.ContainerUsage) metrics.ContainerUsage { u.Sampled = nil; return u }
	got := rightsize(indexWorkloads(rightsizeSnapshot()), []metrics.ContainerUsage{
		old(use("shop", "catalog-7d9f-aaaaa", "app", 0.15, 300, day0)),
		old(use("shop", "catalog-7d9f-bbbbb", "app", 0.15, 300, day0)),
		old(use("shop", "checkout-6a1b-ccccc", "app", 0.34, 200, day0)),
	}, model.DefaultCapacityParams(), func(string) bool { return true })
	catalog := itemOf(t, got, "catalog")
	if catalog.Suggestion != nil || catalog.LowerHeld == nil || catalog.LowerHeld.Reason != model.RightsizingHeldNoHourly || catalog.LowerHeld.Estimate == nil {
		t.Fatalf("旧版 Agent 的调低：%+v %+v", catalog.Suggestion, catalog.LowerHeld)
	}
	if checkout := itemOf(t, got, "checkout"); checkout.Suggestion == nil || checkout.Suggestion.Code != model.SuggestRaiseRequest {
		t.Fatalf("调高照旧：%+v", checkout.Suggestion)
	}
}

// 已经不在的历史 Pod 不算现在的副本：现在的 bbbbb 没有读数，旧 ReplicaSet 的 zzzzz 有也不行
func TestRightsize_HistoricalPodNotCurrentReplica(t *testing.T) {
	full := hoursOf(allHours)
	catalog := rightsizeCatalog(t, []metrics.ContainerUsage{
		sampledRow("catalog-7d9f-aaaaa", 0.15, 300, day0, day5, full, full),
		sampledRow("catalog-5c4b-zzzzz", 0.15, 300, day0, day5, full, full),
	})
	h := catalog.LowerHeld
	if catalog.Suggestion != nil || h == nil || h.Reason != model.RightsizingHeldReplica || h.UncoveredPods != 1 || h.Pods != 2 {
		t.Fatalf("现在的副本没读数：%+v %+v", catalog.Suggestion, h)
	}
}

// 现在的 Pod 早就采不到了（最后一个读数在两天前），别的 Pod 一直有 ⇒ 不给调低
func TestRightsize_CurrentPodStoppedSampling(t *testing.T) {
	full := hoursOf(allHours)
	stopped := hoursOf([2]string{day0, "2026-11-29T00:00:00Z"})
	catalog := rightsizeCatalog(t, []metrics.ContainerUsage{
		sampledRow("catalog-7d9f-aaaaa", 0.15, 300, day0, day5, full, full),
		sampledRow("catalog-7d9f-bbbbb", 0.15, 300, day0, "2026-11-28T23:59:00Z", stopped, stopped),
	})
	if h := catalog.LowerHeld; catalog.Suggestion != nil || h == nil || h.Reason != model.RightsizingHeldReplica || h.UncoveredPods != 1 {
		t.Fatalf("%+v %+v", catalog.Suggestion, h)
	}
}

// 滚动更新：旧 ReplicaSet 的 Pod 一直到上一小时，新的两个 Pod 这一小时刚起来 ⇒ 并起来连续、现在的 Pod 都在采，照旧给调低
func TestRightsize_RollingUpdateJustHappened(t *testing.T) {
	oldPod := hoursOf([2]string{day0, day5})
	newPod := hoursOf(lastHour)
	catalog := rightsizeCatalog(t, []metrics.ContainerUsage{
		sampledRow("catalog-5c4b-zzzzz", 0.15, 300, day0, "2026-11-30T23:59:00Z", oldPod, oldPod),
		sampledRow("catalog-7d9f-aaaaa", 0.15, 300, day5, day5, newPod, newPod),
		sampledRow("catalog-7d9f-bbbbb", 0.15, 300, day5, day5, newPod, newPod),
	})
	if catalog.Suggestion == nil || catalog.Suggestion.To != 448*mi || catalog.LowerHeld != nil {
		t.Fatalf("%+v %+v", catalog.Suggestion, catalog.LowerHeld)
	}
}

// 解析不了的段跳过（少记 = 更难证明）
func TestHourSet_SkipsBadSpans(t *testing.T) {
	h := hourSet{}
	h.addSpans([]metrics.HourSpan{{From: "x", To: day5}, {From: day0, To: "2026-11-26T02:00:00Z"}})
	if len(h) != 2 || !h[time.Date(2026, 11, 26, 1, 0, 0, 0, time.UTC).Unix()/3600] {
		t.Fatalf("%v", h)
	}
}

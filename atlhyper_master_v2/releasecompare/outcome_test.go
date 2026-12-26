package releasecompare

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
)

// 变慢按 P99 判：P95 涨了写 P95 从多少到多少，P95 没涨写 P99，发布前没有请求时写 P99 与平时最多多少
func TestWorseMetrics_WhichNumbers(t *testing.T) {
	before := model.ReleaseWindow{From: "2026-03-02T09:00:00Z", To: "2026-03-02T09:30:00Z", Requests: 900, ErrorPct: .5, P95Ms: 52, P99Ms: 300}
	verdict := &model.ReleaseVerdict{Status: model.ReleaseVerdictWorse, Metrics: []model.ReleaseVerdictMetric{{Metric: "errorPct", After: 4, High: 1, Worse: true}, {Metric: "p99Ms", After: 900, High: 400, Worse: true}}}
	read := func(before *model.ReleaseWindow, p95 float64) []model.ReleaseWorseMetric {
		return worseMetrics(&model.ReleaseCompare{Before: before, After: &model.ReleaseWindow{Requests: 800, P95Ms: p95, P99Ms: 900, ErrorPct: 4}, Verdict: verdict})
	}
	got := read(&before, 193)
	if len(got) != 2 || got[0].Kind != model.ReleaseWorseErrors || *got[0].Before != .5 || got[0].After != 4 || *got[0].Usual != 1 || got[0].Minutes != 30 {
		t.Fatalf("错误在前：%+v", got)
	}
	if m := got[1]; m.Metric != "p95Ms" || *m.Before != 52 || m.After != 193 || m.Usual != nil {
		t.Errorf("P95 涨了：%+v", m)
	}
	if m := read(&before, 50)[1]; m.Metric != "p99Ms" || *m.Before != 300 || m.After != 900 || *m.Usual != 400 {
		t.Errorf("只有 P99 涨了：%+v", m)
	}
	if m := read(&model.ReleaseWindow{}, 193)[1]; m.Metric != "p99Ms" || m.Before != nil || *m.Usual != 400 {
		t.Errorf("发布前没有请求：%+v", m)
	}
}

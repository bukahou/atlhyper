package releasecompare

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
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

// 每一种情形都有写给模型的话，数与单位写出来；几个服务时各写名字
func TestDescribeAfter(t *testing.T) {
	for _, state := range saidFirst {
		o := model.ReleaseOutcome{State: state, Minutes: 6}
		if worseBefore(state) || state == model.ReleaseAlreadyWorse || state == model.ReleaseAlreadyRecovered {
			before := 52.0
			o.Worse = []model.ReleaseWorseMetric{{Kind: model.ReleaseWorseSlower, Metric: "p95Ms", Before: &before, After: 193, Minutes: 30}}
		}
		if state == model.ReleaseBlip {
			o.Worse, o.Switching = append(o.Worse, model.ReleaseWorseMetric{Kind: model.ReleaseWorseSlower, Metric: "p99Ms", After: 131.6}), &model.ReleaseSwitching{Minutes: 5, Requests: 58, Failed: 5}
		}
		if got := DescribeOutcome(o); got == "" || strings.HasSuffix(got, "，") || strings.Contains(got, "%!") {
			t.Errorf("%s：%q", state, got)
		}
	}
	at := time.Date(2026, 3, 2, 9, 40, 0, 0, time.UTC)
	usual := func(status, now string, after model.ReleaseWindow, metrics ...model.ReleaseVerdictMetric) (*model.ReleaseCompare, string) {
		return &model.ReleaseCompare{Before: &model.ReleaseWindow{From: at.Add(-Side).Format(time.RFC3339), To: at.Format(time.RFC3339), Requests: 600, P95Ms: 52, ErrorPct: .1}, After: &after,
			Verdict: &model.ReleaseVerdict{Status: status, Metrics: metrics}}, now
	}
	worse, still := usual(model.ReleaseVerdictWorse, model.ReleaseStillWorse, model.ReleaseWindow{Requests: 600, P95Ms: 193, ErrorPct: 8},
		model.ReleaseVerdictMetric{Metric: "errorPct", After: 8, High: 1, Worse: true}, model.ReleaseVerdictMetric{Metric: "p99Ms", After: 900, High: 400, Worse: true})
	fine, _ := usual(model.ReleaseVerdictNormal, "", model.ReleaseWindow{Requests: 600})
	it := model.ChangeItem{At: at.Format(time.RFC3339), Kind: "rollout", Detail: json.RawMessage("{}"), Check: &model.ReleaseCheck{Judged: true, Final: true, Services: []model.CheckedService{{Name: "checkout", Compare: worse, Now: still}}}}
	const want = "之后错误变多了（错误率从 0.1% 变成 8%，和发布前 30 分钟比；平时最多 1%）、变慢了（P95 从 52 毫秒变成 193 毫秒，和发布前 30 分钟比），现在还没好"
	if got := DescribeAfter(it, at.Add(time.Hour)); got != want {
		t.Errorf("%s\n要 %s", got, want)
	}
	it.Check.Services = append(it.Check.Services, model.CheckedService{Name: "worker", Compare: fine})
	if got := DescribeAfter(it, at.Add(time.Hour)); got != "checkout "+want+"；worker 之后没有变差" {
		t.Error(got)
	}
	it.Check = nil
	if got := DescribeAfter(it, at.Add(time.Hour)); got != "" {
		t.Errorf("以前的发布不写：%q", got)
	}
}

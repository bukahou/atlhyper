package releasecompare

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// 平时最多：错误率 1%、P99 200 毫秒
var usualOfWeb = map[string]model.ReleaseUsualRange{"errorPct": {Metric: "errorPct", High: 1}, "p99Ms": {Metric: "p99Ms", High: 200}}

func win(minutes int, requests int64, errorPct, p95, p99 float64) *model.ReleaseWindow {
	from := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	return &model.ReleaseWindow{From: from.Format(time.RFC3339), To: from.Add(time.Duration(minutes) * time.Minute).Format(time.RFC3339), Requests: requests, ErrorPct: errorPct, P50Ms: p95 / 3, P95Ms: p95, P99Ms: p99}
}

// reading 要用时才查的两段都给现成的
func reading(lately, settled *model.ReleaseWindow) extraReads {
	return extraReads{lately: func() (*model.ReleaseWindow, error) { return lately, nil }, settled: func() (*model.ReleaseWindow, error) { return settled, nil }}
}

// 前后三段的数 → 判成什么；要不要多查发布前最后几分钟。换完之后与整个发布后一样（换版没有另外带来什么）
func TestJudgeCompare(t *testing.T) {
	calm := win(30, 600, .1, 60, 120)
	for name, c := range map[string]struct {
		before, lately, after *model.ReleaseWindow
		status                string
		reads                 int
	}{
		"平常的发布：不多查":           {calm, nil, win(30, 600, .1, 60, 120), model.ReleaseVerdictNormal, 0},
		"变慢":                  {calm, win(5, 100, 0, 60, 120), win(30, 600, .1, 225, 450), model.ReleaseVerdictWorse, 1},
		"修复版只好了一点":            {win(30, 600, .1, 500, 1200), win(5, 100, 0, 600, 1200), win(30, 600, .1, 550, 1100), model.ReleaseVerdictAlready, 1},
		"差了一点点，不到一截":          {win(30, 600, .1, 500, 1000), win(5, 100, 0, 500, 1000), win(30, 600, .1, 700, 1400), model.ReleaseVerdictAlready, 1},
		"P95、P99 都到一倍半":       {win(30, 600, .1, 500, 1000), win(5, 100, 0, 500, 1000), win(30, 600, .1, 750, 1500), model.ReleaseVerdictWorse, 1},
		"只有 P99 慢了一倍多：说不准，不算": {win(30, 600, .1, 60, 250), win(5, 100, 0, 60, 250), win(30, 600, .1, 60, 600), model.ReleaseVerdictAlready, 1},
		"只有 P99，慢了三倍":         {win(30, 600, .1, 60, 250), win(5, 100, 0, 60, 250), win(30, 600, .1, 60, 750), model.ReleaseVerdictWorse, 1},
		"高过平时一点点、绝对差很小":       {win(30, 600, .1, 100, 210), win(5, 100, 0, 20, 210), win(30, 600, .1, 200, 255), model.ReleaseVerdictAlready, 1},

		"十分钟前开始三成失败，修复版没管用":    {win(30, 600, 10, 60, 120), win(5, 100, 30, 60, 120), win(30, 600, 30, 60, 120), model.ReleaseVerdictAlready, 1},
		"发布前两成失败，发布后三成半":       {win(30, 600, 20, 60, 120), win(5, 100, 20, 60, 120), win(30, 600, 35, 60, 120), model.ReleaseVerdictWorse, 1},
		"发布前两成失败，发布后两成半":       {win(30, 600, 20, 60, 120), win(5, 100, 20, 60, 120), win(30, 600, 25, 60, 120), model.ReleaseVerdictAlready, 1},
		"发布前几分钟碰巧错一个，发布后真的错多了": {win(30, 180, .56, 60, 120), win(5, 30, 3.33, 60, 120), win(30, 180, 8, 60, 120), model.ReleaseVerdictWorse, 1},
		"发布前几分钟碰巧有一个慢的，发布后真的慢": {win(30, 600, 0, 60, 120), win(5, 60, 0, 60, 900), win(30, 600, 0, 225, 450), model.ReleaseVerdictWorse, 1},

		"发布前请求太少：只和平时比":  {win(30, 12, 50, 500, 1200), nil, win(30, 600, .1, 500, 1200), model.ReleaseVerdictWorse, 0},
		"最后几分钟太少：看整段":    {win(30, 90, 0, 500, 1200), win(5, 9, 0, 60, 120), win(30, 90, 0, 480, 1100), model.ReleaseVerdictAlready, 1},
		"发布前没有请求":        {win(30, 0, 0, 0, 0), nil, win(30, 600, .1, 225, 450), model.ReleaseVerdictWorse, 0},
		"发布后好了":          {win(30, 600, .1, 500, 1200), win(5, 100, 0, 600, 1200), win(30, 600, .1, 60, 120), model.ReleaseVerdictBetter, 1},
		"早就好了，与发布无关":     {win(30, 600, .1, 60, 1200), win(5, 100, 0, 60, 120), win(30, 600, .1, 60, 120), model.ReleaseVerdictNormal, 1},
		"在线上下一点点晃：不说好了":  {win(30, 600, .1, 60, 210), win(5, 100, 0, 60, 210), win(30, 600, .1, 60, 195), model.ReleaseVerdictNormal, 1},
		"又慢又错，只有错是新来的":   {win(30, 600, 0, 500, 1200), win(5, 100, 0, 600, 1200), win(30, 600, 8, 550, 1100), model.ReleaseVerdictWorse, 1},
		"发布后请求太少：先于别的说明": {win(30, 600, .1, 500, 1200), nil, win(30, 12, 0, 500, 1200), model.ReleaseVerdictFewSamples, 0},
	} {
		t.Run(name, func(t *testing.T) {
			reads := 0
			got := &model.ReleaseCompare{Before: c.before, After: c.after}
			if err := judgeCompare(got, usualOfWeb, true, extraReads{lately: func() (*model.ReleaseWindow, error) { reads++; return c.lately, nil }, settled: func() (*model.ReleaseWindow, error) { return c.after, nil }}); err != nil {
				t.Fatal(err)
			}
			if got.Verdict.Status != c.status || reads != c.reads {
				t.Errorf("判成 %s（%+v）、多查 %d 次；要 %s、%d 次", got.Verdict.Status, got.Verdict.Metrics, reads, c.status, c.reads)
			}
		})
	}
	// 又慢又错、只有错是这次发布带来的：只点名错误
	both := &model.ReleaseCompare{Before: win(30, 600, 0, 500, 1200), After: win(30, 600, 8, 550, 1100)}
	_ = judgeCompare(both, usualOfWeb, true, reading(win(5, 100, 0, 600, 1200), both.After))
	if got := worseMetrics(both); len(got) != 1 || got[0].Kind != model.ReleaseWorseErrors {
		t.Errorf("%+v", got)
	}
}

// 「从多少到多少」不写反：发布前请求太少的那几个不拿来当「从多少」，碰巧高的那几分钟也不拿来写
func TestWorseMetrics_NeverBackwards(t *testing.T) {
	for name, c := range map[string]*model.ReleaseCompare{
		"发布前只有十几个请求":    {Before: win(30, 12, 0, 500, 1300), After: win(30, 600, 0, 500, 1200)},
		"最后几分钟碰巧错一个高一些": {Before: win(30, 180, 1.2, 60, 120), Lately: win(5, 30, 3.33, 60, 120), After: win(30, 180, 2, 60, 120)},
	} {
		_ = judgeCompare(c, usualOfWeb, true, reading(nil, c.After))
		got := worseMetrics(c)
		if c.Verdict.Status != model.ReleaseVerdictWorse || len(got) != 1 || got[0].Before != nil || got[0].Usual == nil {
			t.Errorf("%s：%s %+v", name, c.Verdict.Status, got)
		}
	}
}

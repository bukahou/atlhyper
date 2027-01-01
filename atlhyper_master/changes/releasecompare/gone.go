package releasecompare

import (
	"math"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// gone.go 发布后请求几乎没了：新版接不到请求（端口、路由、就绪检查不对），错误率与延迟都无从谈起，只看它们会写成「请求太少，看不出」。
//
// 要排除的：发布前就没了；别的服务也一起少了（采集器停了、采样改了）；前几天这个时候本来就没人用

const (
	// metricRequests 判的是每分钟的请求数（model.ReleaseVerdictMetric.Metric）：After 之后每分钟几个，High 发布前每分钟几个
	metricRequests = "requests"
	// goneShare 不到发布前的这么多，算几乎没了；goneBack 回到这么多，算回来了。中间的（少了一半）不说：常常只是到了没人用的时候
	goneShare, goneBack = 0.1, 0.5
	// goneExpected 照发布前的样子，这一段里至少该来这么多个，才说得出没了；这一段至少这么久
	goneExpected = 10
	goneMinutes  = 5
	// othersSteady 别的服务合起来还有平时的这么多，才说明只是它没了
	othersSteady = 0.5
	// freshWithin 只有这一个服务时，指标还在来（采集器没停）才算
	freshWithin = 5 * time.Minute
)

// goneReads 判请求没没了另外要知道的
type goneReads struct {
	steady func() bool                                               // 别的服务的请求没有一起少
	usual  func(w *model.ReleaseWindow) (perMinute float64, ok bool) // 前几天这个时候每分钟几个
}

// perMinute 这一段里每分钟几个请求；没有长度的为 0
func perMinute(w *model.ReleaseWindow) float64 {
	from, err1 := time.Parse(time.RFC3339, w.From)
	to, err2 := time.Parse(time.RFC3339, w.To)
	if err1 != nil || err2 != nil || !to.After(from) {
		return 0
	}
	return float64(w.Requests) / to.Sub(from).Minutes()
}

// judgeGone 发布前够数、之后（或换完之后）不到一成：给出判的那一项；不是为 nil
func judgeGone(c *model.ReleaseCompare, read extraReads) (*model.ReleaseVerdictMetric, error) {
	if !enoughRequests(c.Before) || c.After == nil || windowMinutes(c.After) < goneMinutes || read.gone.steady == nil {
		return nil, nil
	}
	was, w := perMinute(c.Before), c.After
	if perMinute(w) > goneBack*was {
		return nil, nil
	}
	if perMinute(w) > goneShare*was { // 换版那几分钟旧的还在接：看换完之后
		settled, err := read.settled()
		if err != nil {
			return nil, err
		}
		if w = settled; windowMinutes(w) < goneMinutes || perMinute(w) > goneShare*was {
			return nil, nil
		}
	}
	if was*float64(windowMinutes(w)) < goneExpected || !read.gone.steady() {
		return nil, nil
	}
	if usual, ok := read.gone.usual(w); ok && perMinute(w) >= goneBack*usual {
		return nil, nil
	}
	if c.Lately == nil {
		lately, err := read.lately()
		if err != nil {
			return nil, err
		}
		c.Lately = lately
	}
	if perMinute(c.Lately) <= goneShare*was { // 发布之前就没了
		return nil, nil
	}
	return &model.ReleaseVerdictMetric{Metric: metricRequests, After: tenths(perMinute(w)), High: tenths(was), Worse: true}, nil
}

// goneBefore 先看的那一次判过请求几乎没了的那一项；没有为 nil
func goneBefore(first *model.ReleaseVerdict) *model.ReleaseVerdictMetric {
	if first == nil {
		return nil
	}
	for _, m := range first.Metrics {
		if m.Metric == metricRequests && m.Worse {
			return &m
		}
	}
	return nil
}

func tenths(v float64) float64 { return math.Round(v*10) / 10 }

// steadyOthers 别的服务合起来的请求没有一起少；一个别的服务都没有时，看指标还在不在来
func steadyOthers(before, after float64, snap *cluster.ClusterSnapshot, now time.Time) bool {
	if before > 0 {
		return after >= othersSteady*before
	}
	f := snap.OTel.Freshness
	return f != nil && !f.MetricsAt.IsZero() && now.Sub(f.MetricsAt) <= freshWithin
}

// goneNow 判成请求几乎没了的，现在回来了没有；没判这一项的 judged 为假
func goneNow(v *model.ReleaseVerdict, now *model.ReleaseWindow, span time.Duration) (state string, judged bool) {
	for _, m := range v.Metrics {
		if m.Metric != metricRequests || !m.Worse {
			continue
		}
		if float64(now.Requests)/span.Minutes() < goneBack*m.High {
			return model.ReleaseStillWorse, true
		}
		return model.ReleaseRecovered, true
	}
	return "", false
}

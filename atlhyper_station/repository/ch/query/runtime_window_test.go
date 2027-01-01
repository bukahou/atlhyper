package query

import (
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
)

// 长范围（7 天每格约 2.8 小时）：一格里先后存在的 Pod（发版换了几次）不相加，只合计这一格末尾同时在报的 Pod；
// 「在上报的 Pod」只数时间窗末尾还在报的
func TestAggregateRuntime_SameMomentAcrossPods(t *testing.T) {
	const step = 10080
	b0 := rt0
	end := b0.Add(2*step*time.Second - time.Minute)
	samples := []runtimeSample{
		// 第一格：p1 → p2 → p3 先后替换，各 48 个协程
		{at: b0, last: b0.Add(30 * time.Minute), name: "go.goroutine.count", pod: "p1", value: 48},
		{at: b0, last: b0.Add(time.Hour), name: "go.goroutine.count", pod: "p2", value: 48},
		{at: b0, last: b0.Add(step*time.Second - 20*time.Second), name: "go.goroutine.count", pod: "p3", value: 48},
		// 第二格：p3 与扩容出来的 p4 同时在报，合计
		{at: b0.Add(step * time.Second), last: end, name: "go.goroutine.count", pod: "p3", value: 50},
		{at: b0.Add(step * time.Second), last: end.Add(-40 * time.Second), name: "go.goroutine.count", pod: "p4", value: 30},
	}
	out := aggregateRuntimeAt(samples, nil, step, end)
	var g *apm.RuntimeSeries
	for i := range out.Series {
		if out.Series[i].Metric == apm.RuntimeGoroutines {
			g = &out.Series[i]
		}
	}
	if g == nil || len(g.Points) != 2 || g.Points[0].Value != 48 || g.Points[1].Value != 80 {
		t.Fatalf("每格合计这一格末尾同时在报的 Pod：%+v", g)
	}
	if len(out.Pods) != 2 || out.Pods[0] != "p3" || out.Pods[1] != "p4" {
		t.Errorf("在上报的 Pod 只数时间窗末尾还在报的：%v", out.Pods)
	}
}

// 行数到了上限：按时间倒序取、截掉的是最早的；最早那一格可能不全，去掉并标出从哪一格起
func TestTrimTruncatedRuntime(t *testing.T) {
	b := func(i int) time.Time { return rt0.Add(time.Duration(i) * time.Minute) }
	newestFirst := []runtimeSample{{at: b(3)}, {at: b(3)}, {at: b(2)}, {at: b(2)}, {at: b(1)}}
	kept, truncated := trimTruncatedRuntime(newestFirst, 4)
	if !truncated || len(kept) != 4 {
		t.Fatalf("超过上限要标截断：%v %d", truncated, len(kept))
	}
	for _, s := range kept {
		if s.at.Equal(b(1)) {
			t.Errorf("最早那一格可能不全，应去掉：%+v", kept)
		}
	}
	if kept, truncated := trimTruncatedRuntime(newestFirst[:2], 4); truncated || len(kept) != 2 {
		t.Errorf("没到上限不截：%v %d", truncated, len(kept))
	}
}

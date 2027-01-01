package alertcond

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 反复过线、数却一直就在线的上下一点点：说得出线定在了平时的水平上；冲得很高的、看得还不够久的、改了指标的不说
func TestLineRange(t *testing.T) {
	start := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	memory := &model.AlertCondition{Metric: "pod.memory_percent", Op: aiops.ConditionOpAbove}
	for name, c := range map[string]struct {
		value  func(m int) float64
		lasts  int
		around bool
		low    float64
		high   float64
	}{
		"58 到 62 之间晃":   {func(m int) float64 { return 58 + float64(m%5) }, 90, true, 58, 62},
		"平时 20，冲到 95":   {func(m int) float64 { return map[bool]float64{true: 95, false: 20}[m%10 == 0] }, 90, false, 20, 95},
		"只看了二十分钟":       {func(m int) float64 { return 58 + float64(m%5) }, 20, false, 58, 62},
		"一直高过线，没有下来过":   {func(m int) float64 { return 61 + float64(m%3) }, 90, false, 61, 63},
		"四个小时前高过一次，早忘了": {func(m int) float64 { return map[bool]float64{true: 95, false: 58 + float64(m%5)}[m == 0] }, 240, true, 58, 62},
	} {
		var r lineRange
		now := start
		for m := range c.lasts + 1 {
			now = start.Add(time.Duration(m) * time.Minute)
			r.note(memory, c.value(m), now)
		}
		got := &aiops.ConditionTrigger{Op: aiops.ConditionOpAbove, Threshold: 60}
		if r.fill(got, now); got.AroundTheLine() != c.around || got.Low != c.low || got.High != c.high {
			t.Errorf("%s：%+v（一直在线上下 %v）", name, got, got.AroundTheLine())
		}
	}
	var r lineRange
	r.note(memory, 59, start)
	r.note(&model.AlertCondition{Metric: "pod.cpu_percent", Op: aiops.ConditionOpAbove}, 5, start.Add(time.Hour))
	got := &aiops.ConditionTrigger{Threshold: 60}
	if r.fill(got, start.Add(time.Hour)); got.Low != 5 || got.Watched != 0 {
		t.Errorf("改了指标的从头看：%+v", got)
	}
}

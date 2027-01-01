package alertcond

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

const (
	// rangeKept 一条条件的数看最近这么久的最低与最高；每 rangeStep 一格
	rangeKept = 3 * time.Hour
	rangeStep = 10 * time.Minute
)

// lineRange 一条条件最近一阵子的数在什么范围里（同一轮看到几个对象的取最过线的）。只在内存里，重启后重新看
type lineRange struct {
	metric, op string
	steps      []rangeCell
}

type rangeCell struct {
	from      time.Time
	low, high float64
}

// note 记下这一轮的数；条件改了看的指标、方向的从头来
func (r *lineRange) note(c *model.AlertCondition, value float64, now time.Time) {
	if r.metric != c.Metric || r.op != c.Op {
		*r = lineRange{metric: c.Metric, op: c.Op}
	}
	if n := len(r.steps); n > 0 && now.Sub(r.steps[n-1].from) < rangeStep {
		last := &r.steps[n-1]
		last.low, last.high = min(last.low, value), max(last.high, value)
		return
	}
	r.steps = append(r.steps, rangeCell{now, value, value})
	for now.Sub(r.steps[0].from) >= rangeKept {
		r.steps = r.steps[1:]
	}
}

// fill 写进这一次的判断
func (r *lineRange) fill(t *aiops.ConditionTrigger, now time.Time) {
	if len(r.steps) == 0 {
		return
	}
	t.Low, t.High, t.Watched = r.steps[0].low, r.steps[0].high, now.Sub(r.steps[0].from)
	for _, cell := range r.steps {
		t.Low, t.High = min(t.Low, cell.low), max(t.High, cell.high)
	}
}

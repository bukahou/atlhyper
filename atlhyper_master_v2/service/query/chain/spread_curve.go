package chain

import (
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// 曲线高过「平时 + 这么多份额 ×（最高 − 平时）」的那几格算坏着；最高比平时高不到 minRise 倍（比例类不到 minRisePoints 个百分点）的看不出坏
const (
	badShare      = 0.25
	minRise       = 1.3
	minRisePoints = 0.5
	// earlyCells 曲线上坏的开始可以比记下的开始早几格；stillCells 最后一格坏的离现在不超过几格算还在坏
	earlyCells = 3
	stillCells = 2
	// apartCells 两段坏的之间，有数、又在平时附近的满几格就分成两段
	apartCells = 3
)

type badSpan struct {
	from, to time.Time
	going    bool
	// parts 起止之间坏着的各段；最后一段的止就是 to
	parts       []timeSpan
	peak, usual *float64
}

type timeSpan struct{ from, to time.Time }

// curveSpan 曲线上真的坏着的那一段（中间好过的分成几段）；said 是别处已经说过的平时多少，没有时取开始之前那一段的中间值；曲线看不出坏（没有数、没比平时高多少）时 ok 为假
func curveSpan(l *model.ChainLane, times []time.Time, step time.Duration, from, to time.Time, live bool, said *float64) (badSpan, bool) {
	if l.Metric == nil || len(l.Values) != len(times) {
		return badSpan{}, false
	}
	first := 0
	for first < len(times) && times[first].Before(from.Add(-earlyCells*step)) {
		first++
	}
	var before []float64
	peak := -1.0
	for i, v := range l.Values {
		switch {
		case v == nil:
		case i < first:
			before = append(before, *v)
		case !times[i].After(to.Add(step)) && *v > peak:
			peak = *v
		}
	}
	usual := 0.0
	known := len(before) >= usualCells
	if known {
		slices.Sort(before)
		usual = before[len(before)/2]
	}
	if said != nil {
		usual, known = *said, true
	}
	rises := peak >= usual*minRise && peak > 0
	if l.Metric.Unit == "percent" {
		rises = peak-usual >= minRisePoints
	}
	if !rises {
		return badSpan{}, false
	}
	line, last, lastValue, good := usual+(peak-usual)*badShare, -1, -1, 0
	var parts []timeSpan
	for i := first; i < len(l.Values); i++ {
		v := l.Values[i]
		if v == nil {
			continue
		}
		lastValue = i
		if *v <= line || times[i].After(to.Add(step)) {
			good++
			continue
		}
		if len(parts) == 0 || good >= apartCells {
			parts = append(parts, timeSpan{from: times[i]})
		}
		parts[len(parts)-1].to = times[i].Add(step)
		last, good = i, 0
	}
	if len(parts) == 0 {
		return badSpan{}, false
	}
	out := badSpan{from: parts[0].from, to: times[last].Add(step), going: live && lastValue-last <= stillCells, parts: parts, peak: &peak}
	if known {
		out.usual = &usual
	}
	return out, true
}

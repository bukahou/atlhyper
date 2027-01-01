package insight

import (
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

const (
	// timeInMajorPct 下游占服务处理时间超过这个百分比才说时间「主要」花在它上（过半）
	timeInMajorPct = 50.0
	// timeInMinPct 不到这个百分比的不提
	timeInMinPct = 1.0
)

// timeInPhrase 服务的时间花在哪个下游上（服务详情、链路页同一句）：过半说「主要」，不过半只说下游里最多的是它；不到 1% 不说
func timeInPhrase(callee string, pct float64) (model.Phrase, bool) {
	params := map[string]any{"callee": callee, "pct": pct}
	switch {
	case pct > timeInMajorPct:
		return model.NewPhrase(phrases.CodeServiceTimeIn, params), true
	case pct >= timeInMinPct:
		return model.NewPhrase(phrases.CodeServiceTimeInMinor, params), true
	}
	return model.Phrase{}, false
}

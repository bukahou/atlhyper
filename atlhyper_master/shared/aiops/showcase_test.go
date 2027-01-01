package aiops

import (
	"slices"
	"testing"
)

// 报错的放出的错，变慢的放最慢的那条请求，内存的放内存走势；以前出过两起以上的另放几次的时刻
func TestShowcaseOf(t *testing.T) {
	detail := func(kind string, before int, evidence ...IncidentEvidence) *IncidentDetail {
		return &IncidentDetail{Incident: Incident{What: &IncidentWhat{Kind: kind}}, Similar: &IncidentSimilar{Count: before}, Evidence: evidence}
	}
	for name, c := range map[string]struct {
		d    *IncidentDetail
		want []string
	}{
		"报错":     {detail(WhatFailing, 0), []string{ShowcaseErrors}},
		"变慢、反复的": {detail(WhatSlow, 3), []string{ShowcaseSlowRequest, ShowcaseRepeats}},
		"内存快满":   {detail(WhatMemoryFilling, 1, IncidentEvidence{Memory: &MemoryFilling{}}), []string{ShowcaseMemory}},
		"副本断了":   {detail(WhatUnavailable, 0), []string{}},
		"什么都没记下": {&IncidentDetail{}, []string{}},
	} {
		if got := ShowcaseOf(c.d); !slices.Equal(got, c.want) {
			t.Errorf("%s：%v", name, got)
		}
	}
}

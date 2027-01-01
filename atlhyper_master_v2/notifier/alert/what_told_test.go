package alert

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 送达记录的标题与发出去的那一句说的是同一件事：同一种说法、同一个数；恢复时数已经回到平时的不写数
func TestAlert_WhatForDelivery(t *testing.T) {
	at := time.Date(2026, 3, 2, 9, 0, 0, 0, time.UTC)
	num := func(v float64) *float64 { return &v }
	slow := func(now float64) *aiops.IncidentProblem {
		return &aiops.IncidentProblem{Signal: aiops.SignalAPMLatency, Usual: &aiops.WorseThanUsual{Unit: aiops.UsualMs, Now: num(now), SameTime: num(230)}}
	}
	for _, c := range []struct {
		name  string
		a     Alert
		kind  string
		now   *float64
		host  string
		empty bool
	}{
		{"变慢了", Alert{Source: SourceIncident, SummaryFacts: &SummaryFacts{Code: SummaryEscalated, At: at, Problem: slow(1240)}}, aiops.WhatSlow, num(1240), "", false},
		{"反复出现的，说里面那一句", Alert{Source: SourceIncident, SummaryFacts: &SummaryFacts{Code: SummaryReoccurring, Count: 3, Inner: &SummaryFacts{Code: SummaryEscalated, At: at, Problem: slow(900)}}}, aiops.WhatSlow, num(900), "", false},
		{"从外面打不开", Alert{Source: SourceIncident, SummaryFacts: &SummaryFacts{Code: SummaryDetector, At: at, Detector: &aiops.DetectorTrigger{Key: "probe_unreachable", Target: "shop.example.com"}}}, aiops.WhatUnreachable, nil, "shop.example.com", false},
		{"恢复，数已经回来了", Alert{Source: SourceIncident, SummaryFacts: &SummaryFacts{Code: SummaryRiskCleared, At: at, Problem: slow(200)}}, aiops.WhatSlow, nil, "", false},
		{"恢复，说不出是什么事", Alert{Source: SourceIncident, SummaryFacts: &SummaryFacts{Code: SummaryClosed, At: at}}, "", nil, "", true},
		{"一组合成的", Alert{Source: SourceIncident, Details: map[string]string{DetailCoGroupCheck: CoGroupCheckTogether}, SummaryFacts: &SummaryFacts{Code: SummaryGroup, Problem: slow(900)}}, "", nil, "", true},
		{"不是事件的", Alert{Source: SourceHeartbeat, SummaryFacts: &SummaryFacts{Code: SummaryAgentOffline}}, "", nil, "", true},
		{"以前落库的，没有结构化内容", Alert{Source: SourceIncident}, "", nil, "", true},
	} {
		w := c.a.What()
		if (w == nil) != c.empty {
			t.Errorf("%s：%+v", c.name, w)
			continue
		}
		if w == nil {
			continue
		}
		var now *float64
		if w.Number != nil {
			now = w.Number.Now
		}
		if w.Kind != c.kind || w.Host != c.host || (now == nil) != (c.now == nil) || now != nil && *now != *c.now {
			t.Errorf("%s：%+v 现在 %v", c.name, w, now)
		}
	}
}

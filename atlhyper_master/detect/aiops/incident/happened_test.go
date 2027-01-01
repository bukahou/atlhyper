package incident

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 还没好的说现在，好了的说最重的那一次；没有存下的旧事件按证据写
func TestWhatOf_LiveAndEnded(t *testing.T) {
	at, usual := time.Date(2026, 1, 8, 4, 0, 0, 0, time.UTC), 0.1
	h := func(now float64) *aiops.Happened {
		return &aiops.Happened{At: at, Problem: &aiops.IncidentProblem{Signal: aiops.SignalAPMErrors, Level: &aiops.SignalLevel{Unit: aiops.UsualPercent, Now: now, Usual: &usual}}}
	}
	stored := aiops.HappenedRecord{Latest: h(9), Worst: h(40)}.JSON()
	if got := *whatOf(aiops.StateIncident, stored).Number.Now; got != 9 {
		t.Errorf("还没好：%v", got)
	}
	if got := *whatOf(aiops.StateRecovery, stored).Number.Now; got != 40 {
		t.Errorf("好了：%v", got)
	}
	if whatOf(aiops.StateStable, "") != nil {
		t.Error("没有存下的为空，由证据写")
	}
	old := aiops.WhatFromEvidence(&aiops.IncidentHeadline{Signal: aiops.SignalContainerCrash, Reason: "CrashLoopBackOff"}, nil, at)
	if old.Kind != aiops.WhatContainer || old.Reason != "CrashLoopBackOff" {
		t.Errorf("%+v", old)
	}
}

// 旧事件的证据一直记到恢复之后：回到平时以内的数不写成坏的时候的数；从外面打不开的写是哪个网址
func TestFromEvidence_OldIncidents(t *testing.T) {
	at, now, usual := time.Date(2026, 1, 8, 4, 0, 0, 0, time.UTC), 57.0, 64.0
	slow := func(v float64) *aiops.IncidentWhat {
		return fromEvidence(&aiops.IncidentHeadline{Signal: aiops.SignalAPMLatency}, []aiops.IncidentEvidence{{Signal: aiops.SignalAPMLatency,
			Usual: &aiops.WorseThanUsual{Unit: aiops.UsualMs, Since: at, Now: &v, SameTime: &usual}}}, at, nil)
	}
	if w := slow(now); w.Kind != aiops.WhatSlow || w.Number.Now != nil || w.Number.Usual == nil {
		t.Errorf("回到平时的：%+v", w.Number)
	}
	if w := slow(400); w.Number.Now == nil || *w.Number.Now != 400 {
		t.Errorf("还高着的：%+v", w.Number)
	}
	down := &aiops.IncidentHeadline{Signal: aiops.SignalAlertCondition, Reason: "probe.consecutive_failures"}
	if w := fromEvidence(down, nil, at, &aiops.IncidentDetector{Key: "probe_unreachable", Target: "shop.example.com"}); w.Kind != aiops.WhatUnreachable || w.Host != "shop.example.com" {
		t.Errorf("%+v", w)
	}
	if w := fromEvidence(down, nil, at, nil); w.Kind != aiops.WhatUnreachable || w.Host != "" {
		t.Errorf("不知道网址：%+v", w)
	}
}

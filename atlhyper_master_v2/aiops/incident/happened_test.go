package incident

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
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

package alertcond

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// blindUntilOverdue 停旧起新的发布，断着的时候外部探测的结果一直没来：到点了读不到数据，转成正常故障。返回转的那一秒
func blindUntilOverdue(t *testing.T, w *releaseWorld) int {
	t.Helper()
	w.h.snaps.snap = w.releaseSnap("Recreate", ptr(17))
	w.down(-10)
	w.at(30)
	w.at(60)
	w.probes.statuses = nil
	for s := 90; s < 3600; s += 30 {
		w.at(s)
		if w.count(aiops.TransitionExpectedOverdue) > 0 {
			return s
		}
	}
	t.Fatalf("一直读不到，到点后该转：%v", w.kinds())
	return 0
}

func (w *releaseWorld) last(kind aiops.TransitionKind) aiops.IncidentTransition {
	w.t.Helper()
	for i := len(w.seen) - 1; i >= 0; i-- {
		if w.seen[i].Kind == kind {
			return w.seen[i]
		}
	}
	w.t.Fatalf("没有 %s：%v", kind, w.kinds())
	return aiops.IncidentTransition{}
}

// 读不到数据、不知道好没好而转成故障之后，探测结果回来了：还打不开的说一次「还坏着」，带上现在的样子；之后不再说
func TestStillDown_DataReturnsStillDown(t *testing.T) {
	w := newReleaseWorld(t)
	at := blindUntilOverdue(t, w)
	overdue := w.last(aiops.TransitionExpectedOverdue)
	if overdue.Overdue.Reason != aiops.OverdueCannotTell || !overdue.BlindFrom.Equal(w.t0.Add(60*time.Second)) {
		t.Fatalf("读不到数据，从最后一次看得到的那一轮起：%+v，从 %v", overdue.Overdue, overdue.BlindFrom)
	}
	w.at(at + 30)
	if n := w.count(aiops.TransitionStillDown); n != 0 {
		t.Fatalf("数据还没回来，不说：%d", n)
	}
	w.down(-10)
	for s := at + 60; s < at+600; s += 30 {
		w.at(s)
	}
	if n := w.count(aiops.TransitionStillDown); n != 1 {
		t.Fatalf("确认还坏着，说一次，得到 %d 次：%v", n, w.kinds())
	}
	got := w.last(aiops.TransitionStillDown)
	if got.IncidentID != overdue.IncidentID || got.ToState != aiops.StateIncident || got.Detector == nil || got.Detector.Target == "" || got.Detector.Value != 3 ||
		got.Severity != overdue.Severity || !got.EpisodeStartedAt.Equal(overdue.EpisodeStartedAt) || got.Expected != nil {
		t.Errorf("带上现在的样子：%+v", got)
	}
}

// 数据回来时已经好了的：不说「还坏着」，走恢复
func TestStillDown_DataReturnsRecovered(t *testing.T) {
	w := newReleaseWorld(t)
	at := blindUntilOverdue(t, w)
	w.up()
	for s := at + 30; s < at+1800; s += 30 {
		w.at(s)
	}
	if w.count(aiops.TransitionStillDown) != 0 || w.count(aiops.TransitionRecoveryStarted) != 1 {
		t.Errorf("已经好了：%v", w.kinds())
	}
}

// 看得见、到点没恢复的：转的时候已经说了坏成什么样，不再补
func TestStillDown_NotAfterOtherReasons(t *testing.T) {
	w := newReleaseWorld(t)
	w.h.snaps.snap = w.releaseSnap("Recreate", ptr(17))
	w.down(-10)
	for s := 30; s < 900; s += 30 {
		w.at(s)
	}
	if w.count(aiops.TransitionExpectedOverdue) != 1 || w.count(aiops.TransitionStillDown) != 0 {
		t.Errorf("到点没恢复：%v", w.kinds())
	}
}

// 主控重启之后数据才回来：照样说（说没说过由通知那边按存着的那一条认）
func TestStillDown_AfterRestart(t *testing.T) {
	w := newReleaseWorld(t)
	at := blindUntilOverdue(t, w)
	w.start()
	w.down(-10)
	for s := at + 30; s < at+300; s += 30 {
		w.at(s)
	}
	if n := w.count(aiops.TransitionStillDown); n != 1 {
		t.Errorf("重启后说一次，得到 %d 次：%v", n, w.kinds())
	}
}

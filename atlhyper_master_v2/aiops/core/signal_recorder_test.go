package core

import (
	"context"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 同一事件一分钟内只累计一次；不同事件互不影响；一小时没动过的记录被清掉
func TestSignalThrottle(t *testing.T) {
	var throttle signalThrottle
	t0 := time.Date(2026, 11, 15, 6, 0, 0, 0, time.UTC)

	if !throttle.due("inc-1", t0) {
		t.Fatal("第一次应累计")
	}
	if throttle.due("inc-1", t0.Add(59*time.Second)) {
		t.Error("一分钟内不应再累计")
	}
	if !throttle.due("inc-2", t0.Add(10*time.Second)) {
		t.Error("另一个事件不受影响")
	}
	if !throttle.due("inc-1", t0.Add(time.Minute)) {
		t.Error("满一分钟应再累计")
	}
	throttle.due("inc-3", t0.Add(2*time.Hour))
	if _, kept := throttle.last["inc-2"]; kept {
		t.Error("一小时没动过的记录应被清掉")
	}
}

// 记信号与定期的恢复检查在两个协程里：前者不得读到后者正在改的条目（带 -race 跑才看得出来）。
// 两边撞上靠时机，所以来回做几轮：每轮都等记信号的那边转起来了再检查恢复
func TestRecordActiveSignals_WhileRecoveryCloses(t *testing.T) {
	const rounds, subjects = 15, 40
	e := newIncidentEngine(openIncidentRepo(t))
	observedSince := time.Now().Add(-24 * time.Hour).Unix() // 观察期早已满，检查一到就关
	for round := range rounds {
		risks := make(map[string]*aiops.SubjectRisk, subjects)
		for i := range subjects {
			key := fmt.Sprintf("shop/deployment/checkout-%d", i)
			e.sm.RestoreEntry(&aiops.StateMachineEntry{
				ClusterID: "c1", SubjectKey: key, IncidentID: fmt.Sprintf("inc-%d-%d", round, i),
				CurrentState: aiops.StateRecovery, RecoveryStartedAt: observedSince,
			})
			risks[key] = &aiops.SubjectRisk{SubjectKey: key}
		}

		recording, closed, stopped := make(chan struct{}), make(chan struct{}), make(chan struct{})
		go func() {
			defer close(stopped)
			e.recordActiveSignals("c1", risks, time.Now())
			close(recording)
			for {
				select {
				case <-closed:
					return
				default:
					e.recordActiveSignals("c1", risks, time.Now())
				}
			}
		}()
		<-recording
		e.sm.CheckRecoveryToStable(context.Background())
		close(closed)
		<-stopped

		if open := e.sm.OpenSubjects("c1"); len(open) != 0 {
			t.Fatalf("观察期满的都应关闭，还剩 %d 起", len(open))
		}
	}
}

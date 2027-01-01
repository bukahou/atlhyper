package postmortem

import (
	"context"
	"runtime"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// switchLevel 测试里中途改档位
type switchLevel struct{ level atomic.Int32 }

func (s *switchLevel) AutoModelCallsAllowed(context.Context) (bool, error) {
	return model.HandlingAt(int(s.level.Load())).AutoModelCalls, nil
}

// 自动起草排在队里（同时只起草一份）时档位改成了只看：轮到它时不再调模型；人点的起草在只看档照常（阳性对照）
func TestPostmortem_QueuedAutoDraftSkippedAfterWatch(t *testing.T) {
	dr := &fakeDrafter{}
	s, _ := newService(t, detail(aiops.StateRecovery, "critical"), dr, 1)
	lv := &switchLevel{}
	lv.level.Store(model.AutonomyInvestigate)
	s.level = lv

	s.sem <- struct{}{} // 占住唯一的起草位：自动起草排在后面
	s.OnIncidentTransition(aiops.IncidentTransition{Kind: aiops.TransitionRecoveryStarted, IncidentID: "inc-1", ReachedIncident: true})
	drafting := func() bool {
		s.mu.Lock()
		defer s.mu.Unlock()
		return s.drafting["inc-1"]
	}
	for deadline := time.Now().Add(5 * time.Second); !drafting(); {
		if time.Now().After(deadline) {
			t.Fatal("自动起草没排上")
		}
		runtime.Gosched()
	}
	lv.level.Store(model.AutonomyWatch)
	<-s.sem
	s.wg.Wait()
	if dr.calls != 0 {
		t.Fatalf("改成只看后，排着的自动起草不应调模型：%d", dr.calls)
	}

	if _, err := s.Draft(context.Background(), "inc-1", toolbase.UserActor(7, "alice", 2), false); err != nil {
		t.Fatal(err)
	}
	s.wg.Wait()
	if dr.calls != 1 {
		t.Errorf("只看档下人点的起草照常：%d", dr.calls)
	}
}

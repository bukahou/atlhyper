package statemachine

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// gatedHandler 记下交来的变化；gate 非空时每条先过它
type gatedHandler struct {
	mu     sync.Mutex
	gate   func(tr aiops.IncidentTransition)
	noted  []string
	got    []string
	active map[string]int // 集群 → 此刻正在处理几条
	most   int            // 同一个集群同时处理的最多几条
}

func label(tr aiops.IncidentTransition) string {
	return fmt.Sprintf("%s/%s:%s", tr.ClusterID, tr.SubjectKey, tr.Kind)
}

func (h *gatedHandler) NoteTransition(tr *aiops.IncidentTransition) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.noted = append(h.noted, label(*tr))
}

func (h *gatedHandler) OnTransition(_ context.Context, tr aiops.IncidentTransition, _ *aiops.SubjectRisk) {
	h.mu.Lock()
	if h.active == nil {
		h.active = map[string]int{}
	}
	h.active[tr.ClusterID]++
	h.most = max(h.most, h.active[tr.ClusterID])
	gate := h.gate
	h.mu.Unlock()
	defer func() {
		h.mu.Lock()
		h.active[tr.ClusterID]--
		h.got = append(h.got, label(tr))
		h.mu.Unlock()
	}()
	if gate != nil {
		gate(tr)
	}
}

func (h *gatedHandler) delivered() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return slices.Clone(h.got)
}

// testMachine 能拨钟的状态机
func testMachine(h TransitionHandler) (*StateMachine, *fakeClock) {
	clock := &fakeClock{current: testEpoch}
	n := 0
	sm := NewStateMachine(h, func(time.Time) string { n++; return fmt.Sprintf("inc-%d", n) })
	sm.SetClock(clock.Now)
	return sm, clock
}

func recovering(clusterID, subject string, since time.Time) *aiops.StateMachineEntry {
	return &aiops.StateMachineEntry{ClusterID: clusterID, SubjectKey: subject, CurrentState: aiops.StateRecovery, IncidentID: "inc-" + clusterID + subject,
		RecoveryStartedAt: since.Unix(), LastEvaluatedAt: since.Unix()}
}

func waitUntil(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("等不到：%s", what)
}

// 一个集群的评估里顺带关闭各集群观察期满的：只等自己的；别的集群正交得慢（写库慢）时不等它，它的那几条由正在交的协程接着交完，先后不乱
func TestCloseRecovered_OnlyWaitsForOwnCluster(t *testing.T) {
	h := &gatedHandler{}
	sm, clock := testMachine(h)
	ctx := context.Background()
	hold := make(chan struct{})
	h.gate = func(tr aiops.IncidentTransition) {
		if tr.ClusterID == "east" {
			<-hold
		}
	}
	sm.RestoreEntry(recovering("east", "a", testEpoch.Add(-7*time.Hour)))
	var closing sync.WaitGroup
	closing.Go(func() { sm.CheckRecoveryToStable(ctx) }) // east 的第一条卡在交出去
	waitUntil(t, "east 的关闭正在交", func() bool { h.mu.Lock(); defer h.mu.Unlock(); return h.active["east"] == 1 })

	clock.Advance(time.Minute)
	sm.RestoreEntry(recovering("east", "b", testEpoch.Add(-7*time.Hour)))
	sm.RestoreEntry(recovering("west", "c", testEpoch.Add(-7*time.Hour)))
	done := make(chan struct{})
	go func() { defer close(done); sm.CloseRecovered(ctx, "west") }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("west 等了 east")
	}
	if got := h.delivered(); !slices.Equal(got, []string{"west/c:closed"}) {
		t.Fatalf("返回时自己的已交完：%v", got)
	}
	if sm.GetEntry("east", "b") != nil {
		t.Error("east 的条目已经关了（内存里当场变），只是还没交")
	}
	close(hold)
	closing.Wait()
	sm.Wait()
	if got := h.delivered(); !slices.Equal(got, []string{"west/c:closed", "east/a:closed", "east/b:closed"}) || h.most != 1 {
		t.Errorf("同一个集群按发生的先后、一条一条来：%v（同时最多 %d 条）", got, h.most)
	}
}

// 处理一条变化时崩了：这个集群的锁与「正在交」都让出来，剩下的由下一次来交
func TestDeliver_HandlerPanicDoesNotWedgeTheCluster(t *testing.T) {
	h := &gatedHandler{}
	sm, _ := testMachine(h)
	ctx := context.Background()
	h.gate = func(aiops.IncidentTransition) { panic("写库的一步崩了") }
	sm.RestoreEntry(recovering("east", "a", testEpoch.Add(-7*time.Hour)))
	func() {
		defer func() {
			if recover() == nil {
				t.Error("应照原样崩给调用方")
			}
		}()
		sm.CloseRecovered(ctx, "east")
	}()
	h.mu.Lock()
	h.gate = nil
	h.mu.Unlock()
	sm.RestoreEntry(recovering("east", "b", testEpoch.Add(-7*time.Hour)))
	done := make(chan struct{})
	go func() { defer close(done); sm.CloseRecovered(ctx, "east") }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("崩过一次之后这个集群卡住了")
	}
	if got := h.delivered(); !slices.Equal(got, []string{"east/a:closed", "east/b:closed"}) {
		t.Errorf("之后的照常交：%v", got)
	}
}

// 问「是不是计划内的」与交变化时都没拿着锁：里面读状态机不会锁死；只有要新开的那一起问一次，交代的起点是开始超过门槛的时刻
func TestPlanAndHandler_CalledWithoutLock(t *testing.T) {
	h := &gatedHandler{}
	sm, clock := testMachine(h)
	ctx := context.Background()
	var asked []Opening
	sm.SetExpected(func(string) (bool, bool) { return false, false }, func(_ context.Context, o Opening) *aiops.ExpectedInterruption {
		sm.RestoreEntry(&aiops.StateMachineEntry{ClusterID: o.ClusterID, SubjectKey: "other", CurrentState: aiops.StateHealthy}) // 要写锁：拿着读锁时也会锁死
		asked = append(asked, o)
		return nil
	})
	h.gate = func(tr aiops.IncidentTransition) { sm.GetEntry(tr.ClusterID, tr.SubjectKey) }
	risk := func(r float64) map[string]*aiops.SubjectRisk {
		return map[string]*aiops.SubjectRisk{"a": {SubjectKey: "a", RFinal: r}, "healthy": {SubjectKey: "healthy"}}
	}
	done := make(chan struct{})
	go func() {
		defer close(done)
		for range 4 {
			sm.Evaluate(ctx, "east", risk(0.4))
			clock.Advance(time.Minute)
		}
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("锁死了")
	}
	if len(asked) != 1 || asked[0].SubjectKey != "a" || !asked[0].Onset.Equal(testEpoch) || !asked[0].At.Equal(testEpoch.Add(2*time.Minute)) {
		t.Errorf("问了 %+v", asked)
	}
	if got := h.delivered(); !slices.Equal(got, []string{"east/a:created"}) || !slices.Equal(h.noted, got) {
		t.Errorf("变化 %v，当下记的 %v", got, h.noted)
	}
}

// 读一个没评估过的集群：什么都没有，也不因此留下一份
func TestReads_UnknownClusterLeavesNothing(t *testing.T) {
	sm, _ := testMachine(&gatedHandler{})
	if _, _, ok := sm.ClearingOf("nowhere", "a", "inc-1"); ok || sm.GetEntry("nowhere", "a") != nil || sm.OpenIncidentOf("nowhere", "a") != "" ||
		len(sm.ActiveIncidents("nowhere")) != 0 || len(sm.OpenSubjects("nowhere")) != 0 {
		t.Error("应什么都没有")
	}
	sm.NoteNewEvidence("nowhere", "inc-1")
	sm.MarkOverdue(context.Background(), "nowhere", "a", "inc-1", "x", nil)
	if n := len(sm.allClusters()); n != 0 {
		t.Errorf("留下了 %d 份", n)
	}
}

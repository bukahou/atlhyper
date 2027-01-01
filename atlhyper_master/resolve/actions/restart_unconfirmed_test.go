package actions

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/kube"
)

// fakeRecords 指令历史：按指令号给出记下的行；err 非空时查询出错
type fakeRecords struct {
	mu   sync.Mutex
	rows map[string]*database.CommandHistory
	err  error
}

func (f *fakeRecords) GetByCommandID(_ context.Context, cmdID string) (*database.CommandHistory, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return nil, f.err
	}
	return f.rows[cmdID], nil
}

func (f *fakeRecords) set(cmdID, status string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.rows == nil {
		f.rows = map[string]*database.CommandHistory{}
	}
	f.rows[cmdID] = &database.CommandHistory{CommandID: cmdID, Status: status}
}

// withPodCreatedAt 在 deploySnap 上加一个属于这个 Deployment 的 Pod，建于 at
func withPodCreatedAt(s *cluster.ClusterSnapshot, at time.Time) *cluster.ClusterSnapshot {
	s.ReplicaSets = []cluster.ReplicaSet{{CommonMeta: kube.CommonMeta{Name: "db-7f", Namespace: "data", OwnerKind: "Deployment", OwnerName: "db"}}}
	s.Pods = []cluster.Pod{{Summary: cluster.PodSummary{Name: "db-7f-a", Namespace: "data", OwnerKind: "ReplicaSet", OwnerName: "db-7f", CreatedAt: at}}}
	return s
}

// 重启的结果没回来（或主控重启后接着观察、没有回执）：期满服务指标达标时，只有拿到执行回执、或看到下发之后新起的 Pod，
// 才记达标；都没有时记 restart_unconfirmed（不把效果记在这次重启上）
func TestPlan_RestartUnconfirmedNotCountedAsMet(t *testing.T) {
	for _, tc := range []struct {
		name     string
		waitErr  error // 等结果时的错误；nil = 拿到成功回执
		resumed  bool  // 主控重启后接手（没有等结果这一步）
		newPod   bool  // 下发之后对象名下有新起的 Pod
		lateAck  string
		wantStat string
		wantCode string
	}{
		{"result_unknown_no_trace", fmt.Errorf("wait: %w", mq.ErrWaitTimeout), false, false, "", model.PlanFailed, model.PlanCodeRestartUnconfirmed},
		{"result_unknown_new_pod", fmt.Errorf("wait: %w", mq.ErrWaitTimeout), false, true, "", model.PlanSucceeded, model.PlanCodeCriteriaMet},
		{"result_unknown_late_ack_success", fmt.Errorf("wait: %w", mq.ErrWaitTimeout), false, false, command.StatusSuccess, model.PlanSucceeded, model.PlanCodeCriteriaMet},
		{"result_unknown_history_still_unknown", fmt.Errorf("wait: %w", mq.ErrWaitTimeout), false, false, command.StatusUnknown, model.PlanFailed, model.PlanCodeRestartUnconfirmed},
		{"acked_success", nil, false, false, "", model.PlanSucceeded, model.PlanCodeCriteriaMet},
		{"resumed_no_trace", nil, true, false, "", model.PlanFailed, model.PlanCodeRestartUnconfirmed},
		{"resumed_new_pod", nil, true, true, "", model.PlanSucceeded, model.PlanCodeCriteriaMet},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			records := &fakeRecords{}
			h.svc.SetCommandRecords(records)
			issuedAt := h.clock.Add(time.Second) // propose 把时钟拨了一秒，批准在这一刻
			h.setSnap(takenAt(withPodCreatedAt(deploySnap(2, "512Mi"), issuedAt.Add(-time.Hour)), issuedAt, false))
			p := h.propose(t, restartChange())
			if tc.resumed {
				h.planInState(t, p.ID, model.PlanProposed, model.PlanExecuting)
				tickAndSettle(h.svc)
				h.svc.wg.Wait()
			} else {
				h.cmds.err = tc.waitErr
				h.approveAndWait(t, p.ID)
			}
			if got := h.get(t, p.ID); got.Status != model.PlanWatching {
				t.Fatalf("先进观察：%s %q", got.Status, lastCode(got))
			}
			if tc.lateAck != "" {
				records.set(h.cmds.reqs[0].CommandID, tc.lateAck)
			}
			h.clock = h.clock.Add(11 * time.Minute)
			podAt := issuedAt.Add(-time.Hour)
			if tc.newPod {
				podAt = issuedAt.Add(20 * time.Second)
			}
			h.setSnap(takenAt(withPodCreatedAt(deploySnap(2, "512Mi"), podAt), h.clock, false))
			tickAndSettle(h.svc)
			got := h.get(t, p.ID)
			if got.Status != tc.wantStat || lastCode(got) != tc.wantCode {
				t.Errorf("%s %q（要 %s %q）", got.Status, lastCode(got), tc.wantStat, tc.wantCode)
			}
		})
	}
}

// 改版前就已结束的方案：库里的终态与步骤原样读出（不按新规则重判）
func TestPlan_EndedRestartReadsUnchanged(t *testing.T) {
	h := newHarness(t)
	p := h.propose(t, restartChange())
	h.planInState(t, p.ID, model.PlanProposed, model.PlanExecuting)
	ctx := context.Background()
	for _, st := range []database.ActionPlanStep{
		{At: h.clock, Status: model.PlanWatching, Actor: actorSystem, CommandID: "cmd-old", Code: model.PlanCodeResultUnknown},
		{At: h.clock.Add(10 * time.Minute), Status: model.PlanSucceeded, Actor: actorSystem, Code: model.PlanCodeCriteriaMet},
	} {
		row, _ := h.svc.repo.Get(ctx, p.ID)
		from := row.Status
		row.Status = st.Status
		if ok, err := h.svc.repo.Transition(ctx, row, from, st); !ok || err != nil {
			t.Fatal(err)
		}
	}
	h.clock = h.clock.Add(time.Hour)
	tickAndSettle(h.svc)
	got := h.get(t, p.ID)
	if got.Status != model.PlanSucceeded || lastCode(got) != model.PlanCodeCriteriaMet {
		t.Errorf("原样读出：%s %q", got.Status, lastCode(got))
	}
}

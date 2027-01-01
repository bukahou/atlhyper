package core

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/expected"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// unseen 这几轮快照里没有这个对象（没采到）
func (p *plannedEngine) unseen(n int) {
	for range n {
		risks := map[string]*aiops.SubjectRisk{}
		p.sm.Evaluate(p.bgCtx, linkCluster, risks)
		p.reviewExpectedDetected(linkCluster, risks)
		p.clock = p.clock.Add(time.Minute)
	}
}

type oneWindow struct{ w *database.MaintenanceWindow }

func (o oneWindow) List(context.Context) ([]*database.MaintenanceWindow, error) {
	return []*database.MaintenanceWindow{o.w}, nil
}

// blindWindow 维护时段里坏的工作负载，时段结束前就采不到了，结束后转成「不知道好没好」。返回引擎与最后看得到它的时刻
func blindWindow(t *testing.T, repo database.AIOpsIncidentRepository, start time.Time) (*plannedEngine, time.Time) {
	t.Helper()
	end := start.Add(20 * time.Minute)
	p := newPlannedEngine(t, repo, nil, start)
	p.expected.judge = expected.Judges{expected.NewWindowJudge(oneWindow{&database.MaintenanceWindow{ID: 1, Name: "upgrade", Kind: database.MaintenanceOnce, StartsAt: &start, EndsAt: &end, Enabled: true}})}
	p.rounds(12, gwSubject, 0.9, noReplicas)
	seenAt := p.clock.Add(-time.Minute)
	p.unseen(30)
	var overdue *aiops.IncidentTransition
	for i := range p.seen {
		if p.seen[i].Kind == aiops.TransitionExpectedOverdue {
			overdue = &p.seen[i]
		}
	}
	if overdue == nil || overdue.Overdue.Reason != aiops.OverdueCannotTell {
		t.Fatalf("时段结束后还采不到，转成不知道好没好：%+v", overdue)
	}
	if !overdue.BlindFrom.Equal(seenAt) {
		t.Errorf("从最后一次看得到的时候起看不到：%v，应为 %v", overdue.BlindFrom, seenAt)
	}
	return p, seenAt
}

// 状态机开的（工作负载）：数据回来、风险还在线上，说一次「还坏着」，带上现在是什么问题；已经回落的不说
func TestStillDown_Workload(t *testing.T) {
	p, _ := blindWindow(t, openIncidentRepo(t), linkT0)
	p.rounds(5, gwSubject, 0.9, noReplicas)
	if n := p.count(aiops.TransitionStillDown); n != 1 {
		t.Fatalf("说一次，得到 %d 次", n)
	}
	for _, tr := range p.seen {
		if tr.Kind == aiops.TransitionStillDown && (tr.ToState != aiops.StateIncident || tr.SubjectKey != gwSubject || tr.Problem == nil || tr.EpisodeStartedAt.IsZero() || tr.IncidentID != p.latest(t).ID) {
			t.Errorf("带上现在是什么问题、从什么时候坏的：%+v", tr)
		}
	}

	healed, _ := blindWindow(t, openIncidentRepo(t), linkT0)
	healed.rounds(20, gwSubject, 0)
	if healed.count(aiops.TransitionStillDown) != 0 || healed.count(aiops.TransitionRecoveryStarted) != 1 {
		t.Errorf("回来时已经好了：还坏着 %d 次、恢复 %d 次", healed.count(aiops.TransitionStillDown), healed.count(aiops.TransitionRecoveryStarted))
	}
}

// 主控重启之后数据才回来：照样说
func TestStillDown_WorkloadAfterRestart(t *testing.T) {
	repo := openIncidentRepo(t)
	now := time.Now().Truncate(time.Second)
	p, _ := blindWindow(t, repo, now)
	again := newPlannedEngine(t, repo, &stubJudge{}, p.clock)
	if err := again.reloadActiveIncidents(context.Background()); err != nil {
		t.Fatal(err)
	}
	again.rounds(5, gwSubject, 0.9, noReplicas)
	if n := again.count(aiops.TransitionStillDown); n != 1 {
		t.Errorf("重启后说一次，得到 %d 次", n)
	}
}

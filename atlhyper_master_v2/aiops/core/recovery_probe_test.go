package core

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/datahub/memory"
)

// 入口一类（探测开的）事件：进入恢复观察时记下失败之后第一次打得开的那次探测，事件页头的服务恢复给出那一刻；
// 快照读不到也照记（不靠快照）。对照：工作负载主体照旧按 Pod 就绪
func TestEngine_RecordsProbeRecoveryForIngressSubject(t *testing.T) {
	ctx := context.Background()
	t0 := time.Date(2026, 1, 1, 8, 5, 0, 0, time.UTC)
	probeOK := t0.Add(30 * time.Second)
	e := newIncidentEngine(openIncidentRepo(t))
	e.store = memory.NewMemoryStore(time.Hour, time.Hour, time.Hour) // 这个集群没有快照

	subject := aiops.IngressEntityKey("shop/gateway")
	tr := func(kind aiops.TransitionKind, from, to aiops.EntityState, at time.Time) aiops.IncidentTransition {
		return aiops.IncidentTransition{Kind: kind, IncidentID: "inc-p1", ClusterID: "c1", SubjectKey: subject, RootCause: subject,
			FromState: from, ToState: to, Severity: "critical", RFinal: 1, PeakRisk: 1, EpisodeStartedAt: t0, At: at,
			Detector: &aiops.DetectorTrigger{Key: "probe_unreachable", Target: "shop.example.com"}}
	}
	risk := &aiops.SubjectRisk{SubjectKey: subject, RFinal: 1}
	e.OnTransition(ctx, tr(aiops.TransitionCreated, aiops.StateHealthy, aiops.StateIncident, t0), risk)
	rec := tr(aiops.TransitionRecoveryStarted, aiops.StateIncident, aiops.StateRecovery, t0.Add(11*time.Minute))
	rec.ClearedAt, rec.ProbeOKAt = t0.Add(42*time.Second), probeOK
	e.OnTransition(ctx, rec, risk)
	got := e.IncidentRecordedRecovery(ctx, "inc-p1")
	if got == nil || !got.At.Equal(probeOK) || got.Basis != aiops.ActualRecoveryProbeOK {
		t.Fatalf("入口事件记下失败之后第一次打得开的时刻 %v，实际 %+v", probeOK, got)
	}
	detail := &aiops.IncidentDetail{}
	detail.Subject, detail.State, detail.StartedAt, detail.DurationS, detail.RoundStartedAt = subject, aiops.StateRecovery, t0, 42, t0
	if r := aiops.ActualRecoveryOf(detail, nil, got, t0.Add(12*time.Minute)); r == nil || r.At == nil || !r.At.Equal(probeOK) || r.Basis != aiops.ActualRecoveryProbeOK {
		t.Fatalf("页头的服务恢复给出那一刻，实际 %+v", r)
	}

	// 没带探测时刻（改版前的进度、重启后补不上）：入口主体照旧不记
	e.OnTransition(ctx, tr(aiops.TransitionRecurred, aiops.StateRecovery, aiops.StateWarning, t0.Add(20*time.Minute)), risk)
	e.OnTransition(ctx, tr(aiops.TransitionRecoveryStarted, aiops.StateWarning, aiops.StateRecovery, t0.Add(31*time.Minute)), risk)
	if got := e.IncidentRecordedRecovery(ctx, "inc-p1"); got != nil {
		t.Fatalf("没带探测时刻的入口事件不记，实际 %+v", got)
	}
}

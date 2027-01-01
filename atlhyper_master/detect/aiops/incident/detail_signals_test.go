package incident

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

func crashingPod(key string, rFinal float64) *aiops.EntityRisk {
	risk := podRisk(key, rFinal)
	risk.Signals = []aiops.RiskSignal{
		{Metric: "container_anomaly", Score: rFinal, Detail: "容器 app: CrashLoopBackOff"},
		{Metric: "deployment_impact", Score: 0.7, Detail: "Deployment shop/api 不可用 67%"},
	}
	return risk
}

// 建事件时把全部成员的信号记进证据；之后每轮评估由 RecordSignals 继续累计；详情里带出证据、结论与时间线展示形态
func TestDetailView_SignalsFromTransitionsAndRecording(t *testing.T) {
	s, _ := openSQLiteStore(t)
	ctx := context.Background()
	risk := workloadRisk(crashingPod(podA, 0.6), crashingPod(podB, 0.5))
	s.ApplyTransition(ctx, change(aiops.TransitionCreated, transitionEpoch, risk), risk)

	later := transitionEpoch.Add(3 * time.Minute)
	s.RecordActivity(ctx, "inc-1", podA, workloadRisk(crashingPod(podA, 0.9), crashingPod(podB, 0.8), crashingPod(podC, 0.8)), later)

	detail := loadDetail(t, s)
	if len(detail.Evidence) != 2 {
		t.Fatalf("应有 2 类证据，实际 %+v", detail.Evidence)
	}
	crash := detail.Evidence[0]
	if crash.Signal != aiops.SignalContainerCrash || crash.AffectedMembers != 3 || crash.Hits != 5 || crash.MaxScore != 0.9 ||
		!crash.FirstSeen.Equal(transitionEpoch) || !crash.LastSeen.Equal(later) || crash.Reason != "CrashLoopBackOff" {
		t.Errorf("容器崩溃证据不对: %+v", crash)
	}
	if detail.Headline == nil || detail.Headline.Signal != aiops.SignalContainerCrash || detail.Headline.TotalMembers != len(detail.Entities) {
		t.Errorf("结论应取分数最高的证据，成员总数取实体表: %+v（实体 %d）", detail.Headline, len(detail.Entities))
	}
	if len(detail.TimelineView) == 0 || detail.TimelineView[0].Kind != aiops.TimelineItemCreated {
		t.Errorf("时间线展示形态应以开事件开头: %+v", detail.TimelineView)
	}
	if detail.Members == nil || detail.Evidence == nil {
		t.Error("成员与证据在 JSON 里应是数组，不是 null")
	}
	if len(detail.Members) != 3 {
		t.Errorf("进行中新出现的成员（podC）应进成员表，实际 %d 个", len(detail.Members))
	}
	for _, m := range detail.Members {
		if m.EntityKey == podA && m.RFinal != 90 {
			t.Errorf("成员风险应按 0–100 给出（0.9 → 90），实际 %v", m.RFinal)
		}
	}
}

// 没有本地信号的成员（风险来自依赖传播）不记证据
func TestRecordActivity_SkipsMembersWithoutLocalSignals(t *testing.T) {
	s, _ := openSQLiteStore(t)
	ctx := context.Background()
	risk := workloadRisk(podRisk(podA, 0.6))
	s.ApplyTransition(ctx, change(aiops.TransitionCreated, transitionEpoch, risk), risk)
	s.RecordActivity(ctx, "inc-1", podA, workloadRisk(&aiops.EntityRisk{EntityKey: podB, RFinal: 0.4}), transitionEpoch.Add(time.Minute))

	detail := loadDetail(t, s)
	if len(detail.Evidence) != 0 || detail.Headline != nil {
		t.Errorf("没有信号时证据为空、结论为 nil: %+v %+v", detail.Evidence, detail.Headline)
	}
}

// 「Job 失败」的证据：信号类型 job_failed，原因码取记录里单独的一项（库里存下、读回），不从原文里取
func TestDetailView_JobFailedReasonFromRecord(t *testing.T) {
	s, _ := openSQLiteStore(t)
	ctx := context.Background()
	job := &aiops.EntityRisk{EntityKey: "shop/job/report-2900", EntityType: "job", Namespace: "shop", Name: "report-2900", RLocal: 0.6, RFinal: 0.6,
		Signals: []aiops.RiskSignal{{Metric: "job_failed", Score: 0.9, Reason: "DeadlineExceeded",
			Detail: "Job 失败: report-2900 DeadlineExceeded（Job was active longer than specified deadline）"}}}
	risk := &aiops.SubjectRisk{SubjectKey: "shop/cronjob/report", RFinal: 0.6, Lead: job, Members: []*aiops.EntityRisk{job}}
	s.ApplyTransition(ctx, change(aiops.TransitionCreated, transitionEpoch, risk), risk)

	detail := loadDetail(t, s)
	if len(detail.Evidence) != 1 {
		t.Fatalf("应有 1 类证据，实际 %+v", detail.Evidence)
	}
	if e := detail.Evidence[0]; e.Signal != aiops.SignalJobFailed || e.Reason != "DeadlineExceeded" {
		t.Errorf("Job 失败的证据不对：%+v", e)
	}
	if h := detail.Headline; h == nil || h.Signal != aiops.SignalJobFailed || h.Reason != "DeadlineExceeded" {
		t.Errorf("结论的主证据：%+v", h)
	}
}

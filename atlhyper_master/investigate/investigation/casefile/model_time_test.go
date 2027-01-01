package casefile

import (
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
	"AtlHyper/model/kube"
)

// 后台分析、深度分析、复盘起草交给模型的上下文：时间都换到显示时区、带偏移，开头写一次是哪个时区
func TestModelContext_AllTimesInOneZoneWithOffset(t *testing.T) {
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Skip("没有时区数据")
	}
	start := time.Date(2026, 12, 7, 13, 7, 0, 0, time.UTC)
	resolved := start.Add(3 * time.Hour)
	inc := &database.AIOpsIncident{ID: "inc-a", ClusterID: "cluster-1", State: "stable", Severity: "high", Subject: "_cluster/host/a.example.com",
		RootCause: "_cluster/host/a.example.com", Source: database.IncidentSourceDetector, DetectorKey: string(model.DetectorProbeUnreachable),
		DetectorTarget: "a.example.com", StartedAt: start, CreatedAt: start, ResolvedAt: &resolved, Recurrence: 1, DurationS: 3600, CoGroupID: "inc-a"}
	timeline := []*database.AIOpsIncidentTimeline{
		{ID: 1, IncidentID: "inc-a", Timestamp: start, EventType: "anomaly_detected", EntityKey: inc.Subject, Detail: "x"},
		{ID: 2, IncidentID: "inc-a", Timestamp: start.Add(10 * time.Minute), EventType: aiops.TimelineRecoveryStarted, EntityKey: inc.Subject},
		{ID: 3, IncidentID: "inc-a", Timestamp: start.Add(20 * time.Minute), EventType: aiops.TimelineRecurrence, EntityKey: inc.Subject},
		{ID: 4, IncidentID: "inc-a", Timestamp: start.Add(40 * time.Minute), EventType: aiops.TimelineRecoveryStarted, EntityKey: inc.Subject},
	}
	member := *inc
	member.ID, member.Subject, member.DetectorTarget, member.CreatedAt = "inc-b", "_cluster/host/b.example.com", "b.example.com", start.Add(30*time.Second)
	other := &database.AIOpsIncident{ID: "inc-x", ClusterID: "cluster-1", State: "incident", Severity: "high", RootCause: "shop/pod/web-1", StartedAt: start.Add(2 * time.Minute)}
	old := &database.AIOpsIncident{ID: "inc-old", ClusterID: "cluster-1", State: "stable", Severity: "high", RootCause: inc.RootCause, StartedAt: start.Add(-48 * time.Hour), DurationS: 600}
	failedAt := start.Add(5 * time.Minute)
	ev := &IncidentEvidence{
		Incident: inc, Timeline: timeline, location: tokyo,
		Entities: []*database.AIOpsIncidentEntity{{IncidentID: "inc-a", EntityKey: inc.Subject, EntityType: "host", RFinal: 0.8},
			{IncidentID: "inc-a", EntityKey: "shop/job/backup", EntityType: "job", RFinal: 0.5}},
		Historical:    []*database.AIOpsIncident{old},
		concurrent:    []*database.AIOpsIncident{other},
		coGroup:       []*database.AIOpsIncident{inc, &member},
		eventsQueried: true,
		events: []*database.ClusterEvent{{InvolvedKind: "Pod", InvolvedNamespace: "shop", InvolvedName: "web-1", Reason: "BackOff", Count: 3,
			FirstTimestamp: start.Add(-time.Minute), LastTimestamp: start.Add(time.Minute), Message: "back-off"}},
		plans: planEvidence{listing: &model.PlanListing{Plans: []*model.ActionPlan{{ID: "plan-1", Title: "重启", Status: model.PlanProposed,
			Steps: []model.PlanStep{{Status: model.PlanProposed, At: start.Add(15 * time.Minute).Format(time.RFC3339), Actor: "ops"}}}}}},
		snapshot: &cluster.ClusterSnapshot{Jobs: []cluster.Job{{CommonMeta: kube.CommonMeta{Namespace: "shop", Name: "backup"},
			Conditions: []cluster.WorkloadCondition{{Type: cluster.JobConditionFailed, Status: "True", Reason: "BackoffLimitExceeded", LastTransitionTime: failedAt.Format(time.RFC3339)}}}}},
	}

	pc := ev.PromptContext(0)
	if !strings.Contains(renderedEvidence(pc), "Asia/Tokyo（UTC+09:00）") {
		t.Errorf("开头写一次时区")
	}
	casefiletest.AssertOneOffset(t, "后台分析", prompts.BuildBackgroundPrompt(pc).User, "+09:00")
	casefiletest.AssertOneOffset(t, "深度分析", prompts.BuildAnalysisUserPrompt(pc), "+09:00")
	casefiletest.AssertOneOffset(t, "复盘起草", prompts.BuildPostmortemUserPrompt(pc, prompts.PostmortemTimes{}, "", nil), "+09:00")
	if strings.Contains(prompts.BuildBackgroundPrompt(pc).User, "UTC（带 Z）") {
		t.Errorf("不再让模型自己换算时区")
	}
}

// renderedEvidence 证据正文（后台摘要的用户消息里就是它）
func renderedEvidence(pc *prompts.IncidentPromptContext) string {
	return prompts.BuildBackgroundPrompt(pc).User
}

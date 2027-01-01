package investigation

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
	"AtlHyper/model/kube"
)

var (
	fullStamp = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})`)
	bareClock = regexp.MustCompile(`\d{1,2}:\d{2}`)
)

// assertOneOffset 文字里的时间都是带偏移的完整时刻、偏移都是 want；去掉它们（与时区说明）之后不剩不带时区的钟点
func assertOneOffset(t *testing.T, name, text, want string) {
	t.Helper()
	stamps := fullStamp.FindAllString(text, -1)
	if len(stamps) == 0 {
		t.Errorf("%s：一个时间都没有？\n%s", name, text)
	}
	for _, s := range stamps {
		if !strings.HasSuffix(s, want) {
			t.Errorf("%s：%s 不是 %s", name, s, want)
		}
	}
	rest := strings.ReplaceAll(fullStamp.ReplaceAllString(text, ""), "UTC"+want, "")
	if left := bareClock.FindAllString(rest, -1); len(left) > 0 {
		t.Errorf("%s：还有不带时区的时间 %v：\n%s", name, left, text)
	}
}

// 后台分析、深度分析（含重新调查时上一次的结论）、复盘起草交给模型的上下文：时间都换到显示时区、带偏移，开头写一次是哪个时区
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
	ev := &incidentEvidence{
		incident: inc, timeline: timeline, location: tokyo,
		entities: []*database.AIOpsIncidentEntity{{IncidentID: "inc-a", EntityKey: inc.Subject, EntityType: "host", RFinal: 0.8},
			{IncidentID: "inc-a", EntityKey: "shop/job/backup", EntityType: "job", RFinal: 0.5}},
		historical:    []*database.AIOpsIncident{old},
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

	pc := ev.promptContext(0)
	if !strings.Contains(renderedEvidence(pc), "Asia/Tokyo（UTC+09:00）") {
		t.Errorf("开头写一次时区")
	}
	assertOneOffset(t, "后台分析", prompts.BuildBackgroundPrompt(pc).User, "+09:00")
	prev, err := previousConclusionFor(tokyo, start.Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	assertOneOffset(t, "深度分析（重新调查）", prompts.BuildAnalysisUserPrompt(pc)+prompts.BuildReinvestigationNote("ops", "看一下", prev), "+09:00")
	assertOneOffset(t, "复盘起草", prompts.BuildPostmortemUserPrompt(pc, prompts.PostmortemTimes{}, "", nil), "+09:00")
	if strings.Contains(prompts.BuildBackgroundPrompt(pc).User, "UTC（带 Z）") {
		t.Errorf("不再让模型自己换算时区")
	}
}

// renderedEvidence 证据正文（后台摘要的用户消息里就是它）
func renderedEvidence(pc *prompts.IncidentPromptContext) string {
	return prompts.BuildBackgroundPrompt(pc).User
}

// previousConclusionFor 重新调查时上一次的结论（读库里的分析报告，时间按显示时区写）
func previousConclusionFor(loc *time.Location, at time.Time) (*prompts.PreviousConclusion, error) {
	e := NewEnricher(&mockIncidentRepo{}, &reportsByIncident{runs: map[string][]*database.AIReport{
		"inc-a": {{IncidentID: "inc-a", Role: "analysis", Trigger: aiops.TriggerManual, RootCauseAnalysis: "入口网关", CreatedAt: at}},
	}}, newMockAIService("{}"))
	e.SetTimeZone(loc)
	return e.previousConclusion(context.Background(), &incidentEvidence{incident: &database.AIOpsIncident{ID: "inc-a", State: "incident", StartedAt: at.Add(-time.Hour)}})
}

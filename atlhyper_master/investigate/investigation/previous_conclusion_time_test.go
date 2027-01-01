package investigation

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 重新调查时带上的上一次的结论：时间换到显示时区、带偏移（别的各节见 casefile 的 TestModelContext_AllTimesInOneZoneWithOffset）
func TestReinvestigationNote_TimeInDisplayZone(t *testing.T) {
	tokyo, err := time.LoadLocation("Asia/Tokyo")
	if err != nil {
		t.Skip("没有时区数据")
	}
	prev, err := previousConclusionFor(tokyo, time.Date(2026, 12, 7, 14, 7, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	casefiletest.AssertOneOffset(t, "重新调查时上一次的结论", prompts.BuildReinvestigationNote("ops", "看一下", prev), "+09:00")
}

// previousConclusionFor 重新调查时上一次的结论（读库里的分析报告，时间按显示时区写）
func previousConclusionFor(loc *time.Location, at time.Time) (*prompts.PreviousConclusion, error) {
	e := NewEnricher(casefile.Sources{IncidentRepo: &casefiletest.MockIncidentRepo{}, ReportRepo: &casefiletest.ReportsByIncident{Runs: map[string][]*database.AIReport{
		"inc-a": {{IncidentID: "inc-a", Role: "analysis", Trigger: aiops.TriggerManual, RootCauseAnalysis: "入口网关", CreatedAt: at}},
	}}}, newMockAIService("{}"))
	e.SetTimeZone(loc)
	return e.previousConclusion(context.Background(), &casefile.IncidentEvidence{Incident: &database.AIOpsIncident{ID: "inc-a", State: "incident", StartedAt: at.Add(-time.Hour)}})
}

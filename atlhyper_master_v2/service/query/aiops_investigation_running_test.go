package query

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/ai"
	"AtlHyper/atlhyper_master_v2/aiops/enricher"
	"AtlHyper/atlhyper_master_v2/model"
)

type runningAnalyzer struct{ job enricher.AnalysisJob }

func (runningAnalyzer) Summarize(context.Context, string) (*enricher.SummarizeResponse, error) {
	return nil, nil
}
func (a runningAnalyzer) AnalysisStatus(string) (enricher.AnalysisJob, bool) { return a.job, true }

// 进行中也给已完成的步骤（每步一个工具，对象从参数里取）
func TestGetIncidentInvestigation_RunningReturnsFinishedSteps(t *testing.T) {
	job := enricher.AnalysisJob{IncidentID: "inc-1", State: enricher.JobRunning, StartedAt: time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC),
		Steps: []ai.AnalyzeStep{{Round: 1, ToolCalls: []ai.ToolCallRecord{
			{Tool: "get_events", Params: `{"namespace":"shop","name":"web-1"}`, ResultSummary: "3 条"},
			{Tool: "get_logs", Params: `{}`, ResultSummary: "无"},
		}}}}
	q := &AIOpsQuery{aiopsAI: runningAnalyzer{job: job}}
	got, err := q.GetIncidentInvestigation(context.Background(), "inc-1")
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.InvestigationRunning || len(got.Steps) != 2 || got.Steps[0].Target != "shop/web-1" || got.Steps[1].Tool != "get_logs" {
		t.Fatalf("got %+v", got)
	}
}

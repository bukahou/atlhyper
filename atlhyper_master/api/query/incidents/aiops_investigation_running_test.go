package incidents

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/investigation"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// runningAnalyzer 内存里的那一次（job）与时间线里记下的最近一次没查完（failed，可为 nil）
type runningAnalyzer struct {
	job    investigation.AnalysisJob
	failed *aiops.InvestigationFailedDetail
}

func (runningAnalyzer) Summarize(context.Context, string) (*investigation.SummarizeResponse, error) {
	return nil, nil
}
func (a runningAnalyzer) AnalysisStatus(string) (investigation.AnalysisJob, bool) {
	return a.job, a.job.IncidentID != ""
}
func (a runningAnalyzer) LatestAnalysisFailure(context.Context, string) (*aiops.InvestigationFailedDetail, error) {
	return a.failed, nil
}
func (runningAnalyzer) LatestBudgetSkip(context.Context, string) (*aiops.InvestigationSkip, error) {
	return nil, nil
}

// 进行中也给已完成的步骤（每步一个工具，对象从参数里取）
func TestGetIncidentInvestigation_RunningReturnsFinishedSteps(t *testing.T) {
	job := investigation.AnalysisJob{IncidentID: "inc-1", State: investigation.JobRunning, StartedAt: time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC),
		Steps: []ai.AnalyzeStep{{Round: 1, ToolCalls: []ai.ToolCallRecord{
			{Tool: "get_events", Params: `{"namespace":"shop","name":"web-1"}`, ResultSummary: "3 条", Access: &toolkit.Access{Permission: "events.read", Sensitivity: toolkit.S0Shape}},
			{Tool: "get_logs", Params: `{}`, ResultSummary: "无", Access: &toolkit.Access{Permission: "pod.logs.read", Sensitivity: toolkit.S2Credential}, Label: "container_logs",
				Withheld: &model.AIToolWithheld{Reason: model.AIToolWithheldSensitivity, Label: "container_logs"}},
		}}}}
	q := &AIOpsQuery{aiopsAI: runningAnalyzer{job: job}}
	got, err := q.GetIncidentInvestigation(context.Background(), "inc-1", allowAllPerms)
	if err != nil {
		t.Fatal(err)
	}
	if got.Status != model.InvestigationRunning || len(got.Steps) != 2 || got.Steps[0].Target != "shop/web-1" || got.Steps[1].Tool != "get_logs" {
		t.Fatalf("got %+v", got)
	}
	if got.Steps[0].Summary != "3 条" || got.Steps[1].Withheld == nil || got.Steps[1].Withheld.Reason != model.AIToolWithheldSensitivity {
		t.Errorf("进行中的步骤同样按规则读回：%+v", got.Steps)
	}
}

func allowAllPerms(string) bool { return true }

type fakeErrorNames map[string]string

func (f fakeErrorNames) ErrorGroupName(_ context.Context, clusterID, fp string) (string, bool) {
	n, ok := f[clusterID+"/"+fp]
	return n, ok
}

// 按指纹查一种错误的那一步写出这种错误的名字（在事件所在的集群里查）；库里没有时写指纹的前 8 位。旧记录按参数读回时同样生效
func TestGetIncidentInvestigation_ErrorStepNamed(t *testing.T) {
	job := investigation.AnalysisJob{IncidentID: "inc-1", State: investigation.JobRunning, StartedAt: time.Date(2026, 12, 2, 3, 0, 0, 0, time.UTC),
		Steps: []ai.AnalyzeStep{{Round: 1, ToolCalls: []ai.ToolCallRecord{
			{Tool: "query_errors", Params: `{"action":"detail","fingerprint":"01be612507c1cd57"}`, ResultSummary: "详情", Access: &toolkit.Access{Permission: "apm.summary.read", Sensitivity: toolkit.S0Shape}},
			{Tool: "query_errors", Params: `{"action":"detail","fingerprint":"ffffffffffffffff"}`, ResultSummary: "没有", Access: &toolkit.Access{Permission: "apm.summary.read", Sensitivity: toolkit.S0Shape}},
		}}}}
	engine := &chainEngine{detail: &aiops.IncidentDetail{Incident: aiops.Incident{ID: "inc-1", ClusterID: "c1"}}}
	q := &AIOpsQuery{aiopsAI: runningAnalyzer{job: job}, aiopsEngine: engine,
		ErrorNames: fakeErrorNames{"c1/01be612507c1cd57": "shop/checkout · TimeoutError"}}
	got, err := q.GetIncidentInvestigation(context.Background(), "inc-1", allowAllPerms)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Steps) != 2 || got.Steps[0].Target != "shop/checkout · TimeoutError" || got.Steps[1].Target != "ffffffff" {
		t.Errorf("%+v", got.Steps)
	}
}

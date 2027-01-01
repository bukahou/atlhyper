package incidents

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

func TestInvestigationOf(t *testing.T) {
	at := time.Date(2026, 11, 30, 5, 21, 0, 0, time.UTC)
	steps := `[{"round":1,"thinking":"x","toolCalls":[{"tool":"get_cluster_risk","params":"{}","resultSummary":"风险分 62"},{"tool":"query_cluster","params":"{}","resultSummary":"OOMKilled"}]}]`
	structured := &database.AIReport{ID: 7, Role: "analysis", Trigger: "auto", CreatedAt: at, DurationMs: 41000, Model: "m", InputTokens: 10, OutputTokens: 2,
		Findings:  `{"summary":"s","rootCause":{"statement":"内存不够","entityKey":"data/pod/db-0"},"confirmed":[{"statement":"最早","basis":"早 1 分钟"}],"ruledOut":null,"open":[],"confidence":0.8}`,
		Proposals: `[{"title":"调到 1Gi","rationale":"估算 800Mi"}]`, InvestigationSteps: steps}
	x, err := investigationOf(structured, allSteps)
	if err != nil {
		t.Fatal(err)
	}
	if x.Status != model.InvestigationDone || !x.Structured || x.Findings.RootCause.EntityKey != "data/pod/db-0" || len(x.Findings.Confirmed) != 1 || x.Findings.RuledOut == nil || len(x.Proposals) != 1 || x.StartedAt != "2026-11-30T05:21:00Z" {
		t.Errorf("结构化报告：%+v", x)
	}
	if len(x.Steps) != 2 || x.Steps[1].Tool != "query_cluster" || x.Steps[0].Round != 1 {
		t.Errorf("步骤摊平：%+v", x.Steps)
	}

	legacy := &database.AIReport{ID: 8, Role: "analysis", CreatedAt: at, Summary: "旧总结", RootCauseAnalysis: "旧根因", Recommendations: `[{"priority":1,"action":"重启","reason":"卡住了","impact":""}]`}
	y, err := investigationOf(legacy, allSteps)
	if err != nil {
		t.Fatal(err)
	}
	if y.Structured || y.Findings.Summary != "旧总结" || y.Findings.RootCause.Statement != "旧根因" || len(y.Proposals) != 1 || y.Proposals[0].Title != "重启" || len(y.Steps) != 0 {
		t.Errorf("旧的文字报告：%+v", y)
	}

	if _, err := investigationOf(&database.AIReport{Findings: "{坏的"}, allSteps); err == nil {
		t.Error("存坏了的结论要报错，不能当没有")
	}
}

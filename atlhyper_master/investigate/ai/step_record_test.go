package ai

import (
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
)

// 读代码的一步：步骤只存「读了什么」那一句，⛔ 不存代码原文；阳性对照：没有那一句的照结果截
func TestStepRecord_KeepsOnlyRecord(t *testing.T) {
	tc := llm.ToolCall{ID: "c1", Name: "code_read_file", Params: `{"repo":"example-org/example-repo","path":"internal/checkout/api.go"}`}
	keep := toolbase.Retention{Store: true}
	rec := stepRecord(tc, "仓库 … 第 1–2 行\nfunc pay() { secretLogic() }", nil, toolOutput{Record: "仓库 … 第 1–2 行", Access: toolkit.Access{Sensitivity: toolkit.S1Content}, Keep: keep})
	if rec.ResultSummary != "仓库 … 第 1–2 行" {
		t.Errorf("只存那一句：%q", rec.ResultSummary)
	}
	rec = stepRecord(tc, "照存的结果", nil, toolOutput{Access: toolkit.Access{Sensitivity: toolkit.S0Shape}, Keep: keep})
	if rec.ResultSummary != "照存的结果" {
		t.Errorf("没有那一句：%q", rec.ResultSummary)
	}
}

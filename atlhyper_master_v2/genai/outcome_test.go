package genai

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

// 「按用途」：出错率按最终是否完成；工具退回给模型的次数与工具真的出错的次数各自合计，不算进出错原因
func TestBuildUses_ToolFailuresNotCallErrors(t *testing.T) {
	done := row("t1", "atlhyper-controller", apm.GenAIAgentIncidentAnalysis, "", t0.Add(time.Hour), 4, 100, 0, 10, 1000)
	done.ToolReturned, done.ToolErrors = 2, 1
	failed := row("t2", "atlhyper-controller", apm.GenAIAgentIncidentAnalysis, "", t0.Add(2*time.Hour), 4, 100, 0, 10, 1000)
	failed.Failed, failed.ErrorTypes, failed.ToolReturned = true, []string{"timeout"}, 3
	u := BuildUses(&apm.GenAICallList{Calls: []apm.GenAICallRow{done, failed}}, nil, t0, t0.Add(6*time.Hour), model.GenAIUsesFilter{}, time.UTC)
	if len(u.Items) != 1 {
		t.Fatalf("一个用途：%+v", u.Items)
	}
	it := u.Items[0]
	if it.ErrorPct != 50 || len(it.Reasons) != 1 || it.Reasons[0].Code != model.GenAIReasonTimeout {
		t.Errorf("出错率按最终是否完成、原因只有让调用失败的那一种：%+v", it)
	}
	if it.ToolReturned != 5 || it.ToolErrors != 1 {
		t.Errorf("工具退回 / 出错的合计：退回 %d 出错 %d", it.ToolReturned, it.ToolErrors)
	}
}

// 单次调用：整次的结果看 invoke_agent 段；工具那一步失败时标在那一步上，写出失败的类别、是不是退回给模型
func TestBuildCall_ToolStepFailedButCallDone(t *testing.T) {
	spans := callSpans()
	for i := range spans.Spans {
		if spans.Spans[i].SpanID == "t1" {
			spans.Spans[i].Failed, spans.Spans[i].ErrorType = true, apm.ToolErrorInvalidParams
		}
	}
	c, err := BuildCall(spans, "a", nil)
	if err != nil {
		t.Fatal(err)
	}
	if c.Failed || c.Reason != "" {
		t.Errorf("调查最终完成，不算出错：failed=%v reason=%q", c.Failed, c.Reason)
	}
	if c.ToolReturned != 1 || c.ToolErrors != 0 {
		t.Errorf("退回 %d 出错 %d", c.ToolReturned, c.ToolErrors)
	}
	var tool *model.GenAIStep
	for i := range c.Steps {
		if c.Steps[i].SpanID == "t1" {
			tool = &c.Steps[i]
		}
	}
	if tool == nil || !tool.Failed || tool.ErrorType != apm.ToolErrorInvalidParams || !tool.Returned {
		t.Errorf("工具那一步：%+v", tool)
	}

	// 调查本身失败（invoke_agent 段出错）才算这次调用出错
	for i := range spans.Spans {
		if spans.Spans[i].SpanID == "a" {
			spans.Spans[i].Failed, spans.Spans[i].ErrorType = true, "timeout"
		}
	}
	c, err = BuildCall(spans, "a", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !c.Failed || c.Reason != model.GenAIReasonTimeout {
		t.Errorf("调查本身失败：failed=%v reason=%q", c.Failed, c.Reason)
	}
}

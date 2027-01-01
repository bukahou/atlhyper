package ai

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
)

// 交报告一直被退回：记下退回了几次、最后一次退回的各处；每一步的工具调用带上它被退回的各处
func TestRunToolLoop_CountsReportRejections(t *testing.T) {
	finish := llm.ToolDefinition{Name: "submit_report"}
	llmc := &obedientLLM{}
	submits := 0
	exec := func(_ context.Context, tc *llm.ToolCall) (string, error) {
		if tc.Name != "submit_report" {
			return "ok", nil
		}
		submits++
		if submits == 1 {
			return "", errors.New("数据库连不上") // 不是参数问题：不算退回
		}
		return "", &toolkit.ParamIssuesError{Issues: []toolkit.ParamIssue{{Field: fmt.Sprintf("proposals[0].change.limits.memory#%d", submits), Category: toolkit.IssueInvalidValue, Section: "change"}}}
	}
	out, err := runToolLoop(context.Background(), llmc, textExec(exec), loopParams{SystemPrompt: "sys", UserPrompt: "u", MaxRounds: 4, Finish: &finish,
		Tools: []llm.ToolDefinition{{Name: "get_events"}, finish}, MaxToolResult: 1000})
	if err != nil || out.Finished {
		t.Fatalf("finished=%v err=%v", out.Finished, err)
	}
	if submits != 2 || out.ReportRejections != 1 {
		t.Fatalf("交了 %d 次，算退回 %d 次（不是参数问题的不算）", submits, out.ReportRejections)
	}
	if len(out.LastReportIssues) != 1 || out.LastReportIssues[0].Field != "proposals[0].change.limits.memory#2" {
		t.Errorf("最后一次退回的各处：%+v", out.LastReportIssues)
	}
	last := out.Steps[len(out.Steps)-1].ToolCalls[0]
	if last.Tool != "submit_report" || len(last.Issues) != 1 || last.Issues[0].Section != "change" {
		t.Errorf("这一步要带被退回的各处：%+v", last)
	}
	if got := out.Steps[len(out.Steps)-2].ToolCalls[0]; got.Issues != nil {
		t.Errorf("不是参数问题的那一步不带：%+v", got)
	}
}

// 交了但都被退回：错误码是 ai_report_rejected（不比对文案），也仍算「没交上报告」
func TestErrorCode_ReportRejected(t *testing.T) {
	err := fmt.Errorf("深度分析: %w", &ReportRejectedError{Rejections: 6, Issues: []toolkit.ParamIssue{{Field: "proposals[0].change", Section: "change"}}})
	if ErrorCode(err) != CodeReportRejected {
		t.Errorf("错误码：%s", ErrorCode(err))
	}
	if !errors.Is(err, ErrReportRejected) || !errors.Is(err, ErrNoReport) {
		t.Error("要能按 ErrReportRejected 与 ErrNoReport 识别")
	}
	var rr *ReportRejectedError
	if !errors.As(err, &rr) || rr.Rejections != 6 {
		t.Errorf("要能取出退回次数：%+v", rr)
	}
	if ErrorCode(fmt.Errorf("x: %w", ErrNoReport)) != CodeNoReport {
		t.Error("真的没交照旧是 ai_no_report")
	}
}

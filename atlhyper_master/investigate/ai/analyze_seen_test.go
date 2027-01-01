package ai

import (
	"context"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
)

// markerExec 取证的结果各带一个独有的记号（按调用 ID），交报告的工具照收
func markerExec(executed *[]string) toolExecFunc {
	return textExec(func(_ context.Context, tc *llm.ToolCall) (string, error) {
		*executed = append(*executed, tc.ID)
		if tc.Name == "submit_report" {
			return "已收到", nil
		}
		return "evidence-" + tc.ID, nil
	})
}

// seenByModel 某段文字有没有作为工具结果出现在已经发给模型的请求里
func seenByModel(requests []*llm.Request, s string) bool {
	for _, req := range requests {
		for _, m := range req.Messages {
			if m.ToolResult != nil && strings.Contains(m.ToolResult.Content, s) {
				return true
			}
		}
	}
	return false
}

// assertStepsSeen 报告收下时，步骤里每一条取证的结果都已经交给过模型（交报告的那一条不算：它的结果是服务端的回执）
func assertStepsSeen(t *testing.T, out *loopOutcome, requests []*llm.Request) {
	t.Helper()
	for _, st := range out.Steps {
		for _, c := range st.ToolCalls {
			if c.Tool == "submit_report" || !strings.HasPrefix(c.ResultSummary, "evidence-") {
				continue
			}
			if !seenByModel(requests, c.ResultSummary) {
				t.Errorf("第 %d 轮的 %s 结果 %q 记进了步骤，但模型交报告前没看到", st.Round, c.Tool, c.ResultSummary)
			}
		}
	}
}

func seenLoopParams() loopParams {
	finish := llm.ToolDefinition{Name: "submit_report"}
	return loopParams{SystemPrompt: "sys", UserPrompt: "u", MaxRounds: 8, Finish: &finish,
		Tools: []llm.ToolDefinition{{Name: "get_events"}, finish}, MaxToolResult: 1000}
}

// 同一轮先取证、再交报告：这一轮不收报告，取证结果交给模型看过、下一轮再交才收
func TestRunToolLoop_SubmitAfterEvidenceInSameRoundWaitsForNextRound(t *testing.T) {
	llmc := &scriptedLLM{rounds: [][]*llm.Chunk{
		{call("c1", "get_events"), call("c2", "submit_report"), done(10, 5)},
		{call("c3", "submit_report"), done(20, 5)},
	}}
	var executed []string
	out, err := runToolLoop(context.Background(), llmc, markerExec(&executed), seenLoopParams())
	if err != nil {
		t.Fatal(err)
	}
	if !out.Finished || out.Rounds != 2 || len(llmc.requests) != 2 {
		t.Fatalf("要再给一轮看结果再交：finished=%v rounds=%d requests=%d", out.Finished, out.Rounds, len(llmc.requests))
	}
	if strings.Join(executed, ",") != "c1,c3" {
		t.Errorf("同一轮的那次交报告不执行：executed=%v", executed)
	}
	assertStepsSeen(t, out, llmc.requests)
	// 第二轮的请求里：取证的结果，以及那次没收下的交报告的回执（每个调用都有回执）
	second := llmc.requests[1].Messages
	var deferred *llm.ToolResult
	for _, m := range second {
		if m.ToolResult != nil && m.ToolResult.CallID == "c2" {
			deferred = m.ToolResult
		}
	}
	if deferred == nil || !deferred.IsError {
		t.Errorf("没收下的那次交报告要回给模型（标为没成），得到 %+v", deferred)
	}
	if out.ReportRejections != 0 {
		t.Errorf("没收下不是参数不合格，不算退回：%d", out.ReportRejections)
	}
}

// 取证失败也算这一轮的新结果：同样等下一轮
func TestRunToolLoop_SubmitAfterFailedEvidenceWaits(t *testing.T) {
	llmc := &scriptedLLM{rounds: [][]*llm.Chunk{
		{call("c1", "get_events"), call("c2", "submit_report"), done(10, 5)},
		{call("c3", "submit_report"), done(20, 5)},
	}}
	var executed []string
	exec := func(_ context.Context, tc *llm.ToolCall) (toolOutput, error) {
		executed = append(executed, tc.ID)
		if tc.Name == "get_events" {
			return toolOutput{}, context.DeadlineExceeded
		}
		return finishOutput("已收到"), nil
	}
	out, err := runToolLoop(context.Background(), llmc, exec, seenLoopParams())
	if err != nil || !out.Finished || out.Rounds != 2 || strings.Join(executed, ",") != "c1,c3" {
		t.Fatalf("finished=%v rounds=%d executed=%v err=%v", out.Finished, out.Rounds, executed, err)
	}
}

// 阳性对照：分两轮（先取证、下一轮交）与原来一样；先交报告再取证：交成功即收尾，后面的取证不执行、不进步骤
func TestRunToolLoop_SubmitOrderControls(t *testing.T) {
	llmc := &scriptedLLM{rounds: [][]*llm.Chunk{
		{call("c1", "get_events"), done(10, 5)},
		{call("c2", "submit_report"), done(20, 5)},
	}}
	var executed []string
	out, err := runToolLoop(context.Background(), llmc, markerExec(&executed), seenLoopParams())
	if err != nil || !out.Finished || out.Rounds != 2 || strings.Join(executed, ",") != "c1,c2" {
		t.Fatalf("分两轮：finished=%v rounds=%d executed=%v err=%v", out.Finished, out.Rounds, executed, err)
	}
	assertStepsSeen(t, out, llmc.requests)
	if !seenByModel(llmc.requests, "evidence-c1") {
		t.Error("阳性对照：分两轮时模型看到过取证结果")
	}

	llmc = &scriptedLLM{rounds: [][]*llm.Chunk{
		{call("c1", "submit_report"), call("c2", "get_events"), done(10, 5)},
	}}
	executed = nil
	out, err = runToolLoop(context.Background(), llmc, markerExec(&executed), seenLoopParams())
	if err != nil || !out.Finished || out.Rounds != 1 || strings.Join(executed, ",") != "c1" {
		t.Fatalf("先交再取证：finished=%v rounds=%d executed=%v err=%v", out.Finished, out.Rounds, executed, err)
	}
	for _, st := range out.Steps {
		for _, c := range st.ToolCalls {
			if c.Tool == "get_events" {
				t.Errorf("没执行的取证不进步骤：%+v", c)
			}
		}
	}
}

// 收尾的几轮里取证本来就不执行：同一轮的交报告照收（没有新结果）
func TestRunToolLoop_ClosingRoundSubmitWithEvidenceAccepted(t *testing.T) {
	p := seenLoopParams()
	p.MaxRounds = 1
	llmc := &scriptedLLM{rounds: [][]*llm.Chunk{
		{call("c1", "get_events"), call("c2", "submit_report"), done(10, 5)},
	}}
	var executed []string
	out, err := runToolLoop(context.Background(), llmc, markerExec(&executed), p)
	if err != nil || !out.Finished || strings.Join(executed, ",") != "c2" {
		t.Fatalf("finished=%v executed=%v err=%v", out.Finished, executed, err)
	}
}

// 没收下的那次交报告不进步骤（里面的改动不算交过），下一轮交上的那次照记
func TestRunToolLoop_DeferredSubmitNotInSteps(t *testing.T) {
	llmc := &scriptedLLM{rounds: [][]*llm.Chunk{
		{call("c1", "get_events"), call("c2", "submit_report"), done(10, 5)},
		{call("c3", "submit_report"), done(20, 5)},
	}}
	var executed []string
	out, err := runToolLoop(context.Background(), llmc, markerExec(&executed), seenLoopParams())
	if err != nil || len(out.Steps) != 2 {
		t.Fatalf("steps=%+v err=%v", out.Steps, err)
	}
	if got := len(out.Steps[0].ToolCalls); got != 1 || out.Steps[0].ToolCalls[0].Tool != "get_events" {
		t.Errorf("第 1 轮只记取证：%+v", out.Steps[0].ToolCalls)
	}
	if got := out.Steps[1].ToolCalls; len(got) != 1 || got[0].Tool != "submit_report" {
		t.Errorf("第 2 轮记交上的那次：%+v", got)
	}
}

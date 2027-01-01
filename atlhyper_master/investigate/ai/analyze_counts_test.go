package ai

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/investigate/llm"
)

// 模型提的调用与真正执行的分开计：先交报告再取证，提了 2 个、执行 1 个
func TestRunToolLoop_RequestedAndExecutedCountedApart(t *testing.T) {
	llmc := &scriptedLLM{rounds: [][]*llm.Chunk{
		{call("c1", "submit_report"), call("c2", "get_events"), done(10, 5)},
	}}
	var executed []string
	out, err := runToolLoop(context.Background(), llmc, markerExec(&executed), seenLoopParams())
	if err != nil || !out.Finished {
		t.Fatalf("out=%+v err=%v", out, err)
	}
	if out.RequestedCalls != 2 || out.ToolCalls != 1 || len(executed) != 1 {
		t.Errorf("提了 %d 个（要 2）、执行 %d 个（要 1）；实际执行 %v", out.RequestedCalls, out.ToolCalls, executed)
	}

	// 同一轮先取证再交：交报告那次没执行，不算执行；收尾轮里不执行的取证也不算
	llmc = &scriptedLLM{rounds: [][]*llm.Chunk{
		{call("c1", "get_events"), call("c2", "submit_report"), done(10, 5)},
		{call("c3", "submit_report"), done(10, 5)},
	}}
	executed = nil
	out, err = runToolLoop(context.Background(), llmc, markerExec(&executed), seenLoopParams())
	if err != nil || out.RequestedCalls != 3 || out.ToolCalls != len(executed) || out.ToolCalls != 2 {
		t.Errorf("提了 %d 个（要 3）、执行 %d 个（要 2）err=%v", out.RequestedCalls, out.ToolCalls, err)
	}

	// 超过每轮上限的不执行，但算模型提过的
	calls := []*llm.Chunk{}
	for i := 0; i < MaxToolCallsPerRound+2; i++ {
		calls = append(calls, call("e"+string(rune('a'+i)), "get_events"))
	}
	llmc = &scriptedLLM{rounds: [][]*llm.Chunk{append(calls, done(1, 1)), {call("s", "submit_report"), done(1, 1)}}}
	executed = nil
	out, _ = runToolLoop(context.Background(), llmc, markerExec(&executed), seenLoopParams())
	if out.RequestedCalls != MaxToolCallsPerRound+3 || out.ToolCalls != MaxToolCallsPerRound+1 {
		t.Errorf("超上限：提了 %d、执行 %d", out.RequestedCalls, out.ToolCalls)
	}
}

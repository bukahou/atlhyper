package ai

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/llm"
)

// 记账一次不漏、一次不重：问过模型的，不论答完、断掉、被拒、被停下，角色额度与提供商累计都恰好一笔；没问过的不记
func TestEveryModelUseIsBilledOnce(t *testing.T) {
	rejected := scriptedRound{err: &llm.HTTPError{Provider: "openai", StatusCode: http.StatusUnauthorized}}
	broken := round(text("半截"), &llm.Chunk{Type: llm.ChunkError, Error: llm.ErrStreamIncomplete, Usage: &llm.Usage{InputTokens: 70}})
	slow := scriptedRound{chunks: []*llm.Chunk{text("先说"), text("一半"), usageDone(llm.FinishStop, 300, 9, 0)}, pace: time.Second, known: &llm.Usage{InputTokens: 300}}
	askStopped := func(t *testing.T, r *loopRig) { r.ask(t, "问", 1500*time.Millisecond) }
	analyzeStopped := func(t *testing.T, r *loopRig) { r.analyze(t, 6, 1500*time.Millisecond, nil) }
	tooBig := func(t *testing.T, r *loopRig) {
		r.analyze(t, 6, 0, func(q *AnalyzeRequest) { q.UserPrompt = strings.Repeat("证", 5000) })
	}
	cases := []struct {
		loopCase
		tokens string // 提供商累计里的 token；空 = 一笔也不该记
	}{
		{loopCase{name: "对话：答完", script: []scriptedRound{answer("好")}, run: asking("问")}, "220"},
		{loopCase{name: "对话：断掉", script: append(lookRounds(1), broken), run: asking("问")}, "180"},
		{loopCase{name: "对话：被拒", script: []scriptedRound{rejected}, run: asking("问")}, "0"},
		{loopCase{name: "对话：停下", script: []scriptedRound{slow}, run: askStopped}, "300"},
		{loopCase{name: "调查：断掉", script: append(lookRounds(1), broken), run: analyzing(6)}, "180"},
		{loopCase{name: "调查：被拒", script: []scriptedRound{rejected}, run: analyzing(6)}, "0"},
		{loopCase{name: "调查：停下", script: []scriptedRound{slow}, run: analyzeStopped}, "300"},
		{loopCase{name: "调查：第一轮就放不进窗口，没有发", window: 2000, run: tooBig}, ""},
		{loopCase{name: "摘要：答完", script: []scriptedRound{answer("好")}, run: completing}, "220"},
		{loopCase{name: "摘要：断掉", script: []scriptedRound{broken}, run: completing}, "70"},
		{loopCase{name: "摘要：被拒", script: []scriptedRound{rejected}, run: completing}, "0"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := &loopRig{script: c.script, window: c.window}
			synctest.Test(t, func(t *testing.T) { c.run(t, r) })
			var provider, role []string
			for _, b := range r.bills {
				switch {
				case strings.HasPrefix(b, "提供商累计"):
					provider = append(provider, b)
				case strings.HasPrefix(b, "角色额度"):
					role = append(role, b)
				}
			}
			want := []string{}
			if c.tokens != "" {
				want = append(want, "提供商累计 调用 1 token "+c.tokens)
			}
			if !slices.Equal(provider, want) || len(role) != len(want) {
				t.Errorf("提供商累计 %q，角色额度 %q，应为 %q", provider, role, want)
			}
		})
	}
}

// 调查、摘要被取消，或调查整体超时：不是提供商的问题，AI 设置页的提供商状态不动（与对话同一个规则）；
// 对照：提供商拒绝了请求照记
func TestStoppedIsNotAProviderError(t *testing.T) {
	slow := scriptedRound{chunks: []*llm.Chunk{text("先说"), text("一半"), usageDone(llm.FinishStop, 300, 9, 0)}, pace: time.Second}
	cases := []struct {
		loopCase
		want []string
	}{
		{loopCase{name: "调查被取消", script: []scriptedRound{slow}, run: func(t *testing.T, r *loopRig) { r.analyze(t, 6, 1500*time.Millisecond, nil) }}, nil},
		{loopCase{name: "调查整体超时", script: []scriptedRound{round(toolCall("w1", "wait_agent", `{"seconds":600}`), usageDone(llm.FinishToolCalls, 1, 1, 0))}, run: analyzing(6)}, nil},
		{loopCase{name: "摘要被取消", script: []scriptedRound{slow}, run: func(t *testing.T, r *loopRig) {
			ctx, cancel := context.WithCancel(context.Background())
			time.AfterFunc(1500*time.Millisecond, cancel)
			_, _ = r.service(t).Complete(ctx, &CompleteRequest{UserPrompt: "事件"})
		}}, nil},
		{loopCase{name: "被提供商拒绝", script: []scriptedRound{{err: &llm.HTTPError{Provider: "openai", StatusCode: http.StatusUnauthorized}}}, run: analyzing(6)}, []string{"error " + errorSummary(CodeAuth)}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			r := &loopRig{script: c.script}
			synctest.Test(t, func(t *testing.T) { c.run(t, r) })
			if !slices.Equal(r.statuses, c.want) {
				t.Errorf("提供商状态 %q，应为 %q", r.statuses, c.want)
			}
		})
	}
}

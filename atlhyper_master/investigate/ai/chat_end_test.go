package ai

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/store/database"
)

// failingMsgRepo 存消息时按条件失败（最终回答 = 不带工具调用的 assistant 消息）
type failingMsgRepo struct {
	memMsgRepo
	failFinal bool
}

func (r *failingMsgRepo) Create(ctx context.Context, m *database.AIMessage) error {
	if r.failFinal && m.Role == "assistant" && m.ToolCalls == "" {
		return errors.New("库写不进去")
	}
	return r.memMsgRepo.Create(ctx, m)
}

func finished(reason llm.FinishReason) *llm.Chunk {
	return &llm.Chunk{Type: llm.ChunkDone, FinishReason: reason, Usage: &llm.Usage{InputTokens: 10, OutputTokens: 5}}
}

// runChatEnd 跑一次提问；repo 为 nil 时用内存库
func runChatEnd(t *testing.T, repo database.AIMessageRepository, userSaved bool, rounds ...[]*llm.Chunk) ([]*ChatChunk, *usageProviderRepo) {
	t.Helper()
	providers := &usageProviderRepo{}
	if repo == nil {
		repo = &memMsgRepo{}
	}
	s := &aiServiceImpl{
		providerRepo: providers, msgRepo: repo, convRepo: memConvRepo{}, tools: toolkit.NewRegistry(),
		newClient: func(llm.Config) (llm.LLMClient, error) { return &scriptedLLM{rounds: rounds}, nil },
	}
	out := make(chan *ChatChunk, 256)
	s.chatLoop(context.Background(), "c1", 7, testCaller(), nil, out, userSaved)
	close(out)
	var chunks []*ChatChunk
	for c := range out {
		chunks = append(chunks, c)
	}
	return chunks, providers
}

// lastDone 流的最后一段：必须是唯一的 done（流总以完成或错误收尾）
func lastDone(t *testing.T, chunks []*ChatChunk) *ChatChunk {
	t.Helper()
	if len(chunks) == 0 {
		t.Fatal("流里什么也没有")
	}
	last := chunks[len(chunks)-1]
	if types := chunkTypes(chunks); last.Type != "done" || types["done"] != 1 || types["error"] != 0 {
		t.Fatalf("要以唯一的 done 收尾：%v，最后一段 %s", types, last.Type)
	}
	return last
}

// 答完了 / 输出被截断 / 被安全审核拦下 / 空回答：done 带结束原因；截断与被拦下时写出的文字照存（页面标明没答完）
func TestChatLoop_EndReasons(t *testing.T) {
	cases := []struct {
		name  string
		round []*llm.Chunk
		want  AnalyzeEnd
		saved string // 存下的最终回答
	}{
		{"答完了", []*llm.Chunk{text("集群正常"), finished(llm.FinishStop)}, EndAnswered, "集群正常"},
		{"提供商没给停止原因", []*llm.Chunk{text("集群正常"), done(10, 5)}, EndAnswered, "集群正常"},
		{"输出到了上限", []*llm.Chunk{text("前半段"), finished(llm.FinishLength)}, EndOutputTruncated, "前半段"},
		{"被安全审核拦下", []*llm.Chunk{text("一部分"), finished(llm.FinishContentFilter)}, EndContentFiltered, "一部分"},
		{"空回答", []*llm.Chunk{finished(llm.FinishStop)}, EndNoAnswer, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			repo := &memMsgRepo{}
			chunks, providers := runChatEnd(t, repo, true, c.round)
			d := lastDone(t, chunks)
			if d.End != c.want || d.NotSaved {
				t.Errorf("end = %q notSaved = %v，要 %q、已存", d.End, d.NotSaved, c.want)
			}
			var finals []string
			for _, m := range repo.saved {
				if m.Role == "assistant" {
					finals = append(finals, m.Content)
				}
			}
			if c.saved == "" && len(finals) != 0 || c.saved != "" && (len(finals) != 1 || finals[0] != c.saved) {
				t.Errorf("存下的回答 = %q，要 %q", finals, c.saved)
			}
			if providers.calls != 1 {
				t.Errorf("用量照记一次：%d", providers.calls)
			}
		})
	}
}

// 输出到了上限的那一轮带着工具调用：参数可能是半截的，一个都不执行，按截断收尾
func TestChatLoop_TruncatedRoundDoesNotRunTools(t *testing.T) {
	chunks, _ := runChatEnd(t, nil, true, []*llm.Chunk{text("先查一下"), call("c1", "get_events"), finished(llm.FinishLength)})
	if d := lastDone(t, chunks); d.End != EndOutputTruncated {
		t.Errorf("end = %q", d.End)
	}
	if types := chunkTypes(chunks); types["tool_call"] != 0 || types["tool_result"] != 0 {
		t.Errorf("截断那一轮的工具不执行：%v", types)
	}
}

// 回答或提问没存上：done 带 notSaved（页面据此保留流里的回答、标明没存上）；存上了的不带（阳性对照见上）
func TestChatLoop_NotSaved(t *testing.T) {
	t.Run("最终回答没存上", func(t *testing.T) {
		chunks, providers := runChatEnd(t, &failingMsgRepo{failFinal: true}, true, []*llm.Chunk{text("集群正常"), finished(llm.FinishStop)})
		d := lastDone(t, chunks)
		if !d.NotSaved || d.End != EndAnswered {
			t.Errorf("notSaved = %v end = %q", d.NotSaved, d.End)
		}
		if providers.calls != 1 {
			t.Errorf("没存上也照记用量一次：%d", providers.calls)
		}
	})
	t.Run("提问没存上", func(t *testing.T) {
		chunks, _ := runChatEnd(t, nil, false, []*llm.Chunk{text("集群正常"), finished(llm.FinishStop)})
		if d := lastDone(t, chunks); !d.NotSaved {
			t.Error("提问没存上时 done 要带 notSaved")
		}
	})
}

// 工具轮次用尽、回了「已用完」之后模型仍只要调工具：按没有结论收尾（不当成答完了），只发一个 done
func TestChatLoop_ToolRoundsSpentNoAnswer(t *testing.T) {
	var rounds [][]*llm.Chunk
	for i := 0; i < maxToolRounds+2; i++ {
		rounds = append(rounds, []*llm.Chunk{call("c", "get_events"), finished(llm.FinishToolCalls)})
	}
	chunks, _ := runChatEnd(t, nil, true, rounds...)
	if d := lastDone(t, chunks); d.End != EndNoAnswer {
		t.Errorf("end = %q，要 no_answer", d.End)
	}
}

// 出错：以唯一的 error 收尾、不发 done
func TestChatLoop_ErrorEndsWithError(t *testing.T) {
	chunks, _ := runChatEnd(t, nil, true, []*llm.Chunk{text("半截")}) // 流没有完成标记
	last := chunks[len(chunks)-1]
	if types := chunkTypes(chunks); last.Type != "error" || types["error"] != 1 || types["done"] != 0 {
		t.Errorf("要以唯一的 error 收尾：%v", types)
	}
}

// 提问的结束原因都在 ChatEnds 里、码互不相同
func TestChatEnds_Distinct(t *testing.T) {
	seen := map[AnalyzeEnd]bool{}
	for _, e := range ChatEnds {
		if seen[e] {
			t.Errorf("重复：%s", e)
		}
		seen[e] = true
	}
	for _, e := range []AnalyzeEnd{EndAnswered, EndOutputTruncated, EndContentFiltered, EndNoAnswer} {
		if !seen[e] {
			t.Errorf("ChatEnds 缺 %s", e)
		}
	}
}

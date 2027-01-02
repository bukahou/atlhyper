// stream.go Gemini 的流 → 通用的分段
package gemini

import (
	"context"
	"encoding/json"
	"fmt"
	"iter"

	"google.golang.org/genai"

	"AtlHyper/atlhyper_master/investigate/llm"
)

// readStream 读取流式响应并转换为 Chunk。请求在取第一个分段时才发出去
//
// 有候选给出停止原因（finishReason）才算说完：流里没有另外的结束标志，响应体提前结束时 SDK 也当作读完。
func (c *Client) readStream(ctx context.Context, stream iter.Seq2[*genai.GenerateContentResponse, error], watched *upstream, ch chan<- *llm.Chunk) {
	var lastUsage *llm.Usage
	finished := false
	var finish llm.FinishReason
	calledTools := false
	for resp, err := range stream {
		if err != nil {
			err = redactAPIKey(watched.explain(ctx, err), c.apiKey) // 写日志、往上交之前先抹掉密钥
			log.Error("流式读取错误", "err", err)
			llm.SendChunk(ctx, ch, &llm.Chunk{Type: llm.ChunkError, Usage: lastUsage, Error: err})
			return
		}

		// 既没有候选、也没有用量与提示反馈的一个元素不是回答分段
		if len(resp.Candidates) == 0 && resp.UsageMetadata == nil && resp.PromptFeedback == nil {
			log.Error("流里有一个不是回答分段的元素")
			llm.SendChunk(ctx, ch, &llm.Chunk{Type: llm.ChunkError, Usage: lastUsage, Error: fmt.Errorf("%w：流里有一个不是回答分段的元素", llm.ErrStreamMalformed)})
			return
		}

		// 记录 usage（每次响应可能包含 usage，取最后一个）。提示数已含缓存的部分；
		// 思考另有一项、不在回答的那一项里，按输出计费：算进输出，并单列
		if u := resp.UsageMetadata; u != nil {
			lastUsage = &llm.Usage{
				InputTokens:           int(u.PromptTokenCount),
				OutputTokens:          int(u.CandidatesTokenCount + u.ThoughtsTokenCount),
				CacheReadInputTokens:  int(u.CachedContentTokenCount),
				ReasoningOutputTokens: int(u.ThoughtsTokenCount),
			}
		}

		// 提问本身被拦下：没有候选，也不会再有
		if f := resp.PromptFeedback; f != nil && f.BlockReason != "" && f.BlockReason != genai.BlockedReasonUnspecified {
			finished, finish = true, llm.FinishContentFilter
		}

		// 解析候选响应
		for _, cand := range resp.Candidates {
			if cand.FinishReason != "" && cand.FinishReason != genai.FinishReasonUnspecified {
				finished, finish = true, finishReasonOf(cand.FinishReason)
			}
			if cand.Content == nil {
				continue
			}
			for _, part := range cand.Content.Parts {
				chunk := convertPart(part)
				if chunk != nil && chunk.Type == llm.ChunkToolCall {
					calledTools = true
				}
				if chunk != nil && !llm.SendChunkKnowing(ctx, ch, chunk, lastUsage) {
					return
				}
			}
		}
	}
	if !finished {
		llm.SendChunk(ctx, ch, &llm.Chunk{Type: llm.ChunkError, Usage: lastUsage, Error: llm.ErrStreamIncomplete})
		return
	}
	if finish == llm.FinishStop && calledTools { // 调了工具时 Gemini 给的也是 STOP
		finish = llm.FinishToolCalls
	}
	llm.SendChunk(ctx, ch, &llm.Chunk{Type: llm.ChunkDone, Usage: lastUsage, FinishReason: finish})
}

// finishReasonOf Gemini 的停止原因 → 通用的停止原因；没有对应的为空
func finishReasonOf(r genai.FinishReason) llm.FinishReason {
	switch r {
	case genai.FinishReasonStop:
		return llm.FinishStop
	case genai.FinishReasonMaxTokens:
		return llm.FinishLength
	case genai.FinishReasonSafety, genai.FinishReasonRecitation:
		return llm.FinishContentFilter
	}
	return ""
}

// convertPart 回答里的一段 → Chunk；思考的内容与别的种类不往外发
func convertPart(part *genai.Part) *llm.Chunk {
	switch {
	case part.Thought:
		return nil
	case part.FunctionCall != nil:
		paramsJSON, _ := json.Marshal(part.FunctionCall.Args)
		return &llm.Chunk{
			Type: llm.ChunkToolCall,
			ToolCall: &llm.ToolCall{
				ID:     llm.NewToolCallID(), // 有的型号不给 ID，统一自己编
				Name:   part.FunctionCall.Name,
				Params: string(paramsJSON),
			},
		}
	case part.Text != "":
		return &llm.Chunk{Type: llm.ChunkText, Content: part.Text}
	}
	return nil
}

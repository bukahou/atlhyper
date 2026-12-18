package llm

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// ErrStreamIncomplete 流在没有完成标记的情况下结束（连接中断、提供商没按约定收尾）。
// 半截内容 ⛔ 不能当作完整回答入库。
var ErrStreamIncomplete = errors.New("模型的流在完成前就结束了")

// ErrStreamMalformed 流里有按该厂商格式解不开的分段，或提供商在流里发来了错误对象：这一轮的回答不可信，按提供商出错算
// （由不经 SDK、自己解析流的适配层报出；经 SDK 的由 SDK 报错）
var ErrStreamMalformed = errors.New("模型的流里有解不开的分段或错误对象")

// ErrStopReasonMissing 回答里有工具调用，收尾时却没有明确的停止原因（没给，或适配层认不出那个值）：
// 说不清工具调用是不是完整的，按中断处理（分类同 ErrStreamIncomplete），工具 ⛔ 不执行
var ErrStopReasonMissing = fmt.Errorf("%w：回答里有工具调用，却没有明确的停止原因", ErrStreamIncomplete)

// StopProblem 收尾那一块能不能算正常完成：有工具调用时必须带明确的停止原因（各家认得的值由适配层换成通用值，
// 认不出的为空）；只有文字的回答没给停止原因时照旧算说完。读流（ReadStream）与调用记录（tracedClient）共用这一条
func StopProblem(calledTools bool, reason FinishReason) error {
	if calledTools && reason == "" {
		return ErrStopReasonMissing
	}
	return nil
}

// StreamResult 一轮流式回答读完后的结果
type StreamResult struct {
	Text      string
	ToolCalls []ToolCall
	// Usage 正常完成时是这一轮的用量；出错时是适配层在错误分段里带回的、出错前已知的用量（失败也要记账）
	Usage        *Usage
	FinishReason FinishReason // 正常完成时的停止原因
	ProviderTurn any          // 整轮回答的提供商原始形式，下一轮请求原样带上（见 Message.ProviderTurn）
}

// ReadStream 读完一轮流式回答。各家适配器的流都必须以 ChunkDone 或 ChunkError 结束：
// 通道关闭时两者都没有，视为中断（ErrStreamIncomplete）；ctx 取消返回 ctx.Err()
// （取消与通道关闭同时发生时也按取消算：适配层收到取消后关通道，不是提供商没收尾）。
// 出错时已收到的部分照样返回。onText 每收到一段文字调用一次（可为 nil）。
func ReadStream(ctx context.Context, stream <-chan *Chunk, onText func(string)) (StreamResult, error) {
	var text strings.Builder
	var result StreamResult
	finish := func(err error) (StreamResult, error) {
		result.Text = text.String()
		return result, err
	}
	for {
		select {
		case <-ctx.Done():
			// 被打断的这一轮也记账：读走剩下的块里带的用量
			if u := DrainUsage(stream, drainAfterCancel); u != nil {
				result.Usage = u
			}
			return finish(ctx.Err())
		case chunk, ok := <-stream:
			if !ok {
				if err := ctx.Err(); err != nil {
					return finish(err)
				}
				return finish(ErrStreamIncomplete)
			}
			switch chunk.Type {
			case ChunkText:
				text.WriteString(chunk.Content)
				if onText != nil {
					onText(chunk.Content)
				}
			case ChunkToolCall:
				if chunk.ToolCall != nil {
					result.ToolCalls = append(result.ToolCalls, *chunk.ToolCall)
				}
			case ChunkDone:
				result.Usage = chunk.Usage
				if err := StopProblem(len(result.ToolCalls) > 0, chunk.FinishReason); err != nil {
					return finish(err)
				}
				result.FinishReason = chunk.FinishReason
				result.ProviderTurn = chunk.ProviderTurn
				return finish(nil)
			case ChunkError:
				result.Usage = chunk.Usage
				if chunk.Error == nil {
					return finish(errors.New("LLM 流错误（提供商没有给出原因）"))
				}
				return finish(chunk.Error)
			}
		}
	}
}

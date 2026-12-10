// atlhyper_master_v2/ai/llm/bedrock/stream.go
// ConverseStream 事件 → llm.Chunk
package bedrock

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"AtlHyper/atlhyper_master_v2/ai/llm"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/service/bedrockruntime/types"
)

// pendingTool 进行中的工具调用：入参以 JSON 片段分多次到达
type pendingTool struct {
	id, name string
	input    strings.Builder
}

// pump 读取事件直到流结束，转换后写入 out（不关闭 out）
//
//   - 文本 delta → ChunkText；推理内容（reasoning）不进正文
//   - 工具入参按 contentBlockIndex 拼接，在 contentBlockStop 时校验 JSON 并发出 ChunkToolCall
//   - 流正常结束 → ChunkDone（带 usage）；出错 → ChunkError 且不发 done
//   - 没收到 messageStop 就结束 → 未完成：SDK 读到响应体结束就关事件通道，
//     连接中途断开（unexpected EOF）也按读完处理、不报错
func pump(ctx context.Context, events <-chan types.ConverseStreamOutput, streamErr func() error, out chan<- *llm.Chunk) {
	send := func(c *llm.Chunk) bool {
		select {
		case out <- c:
			return true
		case <-ctx.Done():
			return false
		}
	}
	var usage *llm.Usage
	// fail 出错时把已知的用量一起带回（失败的调用也要记账）
	fail := func(err error) { send(&llm.Chunk{Type: llm.ChunkError, Usage: usage, Error: err}) }

	tools := map[int32]*pendingTool{}
	stopped := false
	var finish llm.FinishReason

	for ev := range events {
		switch e := ev.(type) {
		case *types.ConverseStreamOutputMemberContentBlockStart:
			if start, ok := e.Value.Start.(*types.ContentBlockStartMemberToolUse); ok {
				tools[aws.ToInt32(e.Value.ContentBlockIndex)] = &pendingTool{
					id:   aws.ToString(start.Value.ToolUseId),
					name: aws.ToString(start.Value.Name),
				}
			}

		case *types.ConverseStreamOutputMemberContentBlockDelta:
			switch d := e.Value.Delta.(type) {
			case *types.ContentBlockDeltaMemberText:
				if d.Value != "" && !send(&llm.Chunk{Type: llm.ChunkText, Content: d.Value}) {
					return
				}
			case *types.ContentBlockDeltaMemberToolUse:
				if pt := tools[aws.ToInt32(e.Value.ContentBlockIndex)]; pt != nil {
					pt.input.WriteString(aws.ToString(d.Value.Input))
				}
			}

		case *types.ConverseStreamOutputMemberContentBlockStop:
			idx := aws.ToInt32(e.Value.ContentBlockIndex)
			pt := tools[idx]
			if pt == nil {
				continue
			}
			delete(tools, idx)
			params := pt.input.String()
			if params == "" {
				params = "{}"
			}
			if !json.Valid([]byte(params)) {
				fail(fmt.Errorf("模型返回的工具入参不是合法 JSON（工具 %s）", pt.name))
				return
			}
			if !send(&llm.Chunk{Type: llm.ChunkToolCall, ToolCall: &llm.ToolCall{ID: pt.id, Name: pt.name, Params: params}}) {
				return
			}

		case *types.ConverseStreamOutputMemberMessageStop:
			stopped = true
			finish = finishReasonOf(e.Value.StopReason)

		case *types.ConverseStreamOutputMemberMetadata:
			if u := e.Value.Usage; u != nil {
				usage = usageOf(u)
			}
		}
	}

	if err := streamErr(); err != nil {
		fail(fmt.Errorf("bedrock 流中断: %w", streamError(err)))
		return
	}
	if ctx.Err() != nil {
		fail(ctx.Err())
		return
	}
	if !stopped {
		fail(llm.ErrStreamIncomplete)
		return
	}
	send(&llm.Chunk{Type: llm.ChunkDone, Usage: usage, FinishReason: finish})
}

// usageOf Converse 的输入不含缓存读写（与 Claude 原生接口一致），合计成通用口径
func usageOf(u *types.TokenUsage) *llm.Usage {
	read, write := int(aws.ToInt32(u.CacheReadInputTokens)), int(aws.ToInt32(u.CacheWriteInputTokens))
	return &llm.Usage{
		InputTokens:              int(aws.ToInt32(u.InputTokens)) + read + write,
		OutputTokens:             int(aws.ToInt32(u.OutputTokens)),
		CacheReadInputTokens:     read,
		CacheCreationInputTokens: write,
	}
}

// finishReasonOf Converse 的 stopReason → 通用的停止原因；没见过的值为空
func finishReasonOf(r types.StopReason) llm.FinishReason {
	switch r {
	case types.StopReasonEndTurn, types.StopReasonStopSequence:
		return llm.FinishStop
	case types.StopReasonToolUse:
		return llm.FinishToolCalls
	case types.StopReasonMaxTokens, types.StopReasonModelContextWindowExceeded:
		return llm.FinishLength
	case types.StopReasonGuardrailIntervened, types.StopReasonContentFiltered:
		return llm.FinishContentFilter
	}
	return ""
}

// streamError 流中途的异常是具名类型（HTTP 状态码只在建立流时有），换成通用类别
func streamError(err error) error {
	var (
		throttled   *types.ThrottlingException
		unavailable *types.ServiceUnavailableException
		internal    *types.InternalServerException
		modelErr    *types.ModelStreamErrorException
		modelSlow   *types.ModelTimeoutException
		invalid     *types.ValidationException
	)
	switch {
	case errors.As(err, &throttled):
		return &llm.KindError{Kind: llm.ErrKindRateLimited, Err: err}
	case errors.As(err, &unavailable), errors.As(err, &internal), errors.As(err, &modelErr):
		return &llm.KindError{Kind: llm.ErrKindProviderError, Err: err}
	case errors.As(err, &modelSlow):
		return &llm.KindError{Kind: llm.ErrKindTimeout, Err: err}
	case errors.As(err, &invalid):
		return &llm.KindError{Kind: llm.ErrKindBadRequest, Err: err}
	}
	return err
}

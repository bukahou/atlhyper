// atlhyper_master_v2/ai/analyze_end.go
// 调查（深度分析、复盘起草）为什么停：工具循环给出、Analyze 带回、调用方按它判成败，只在这里定义
package ai

import (
	"fmt"

	"AtlHyper/atlhyper_master_v2/ai/llm"
)

// AnalyzeEnd 一次调查（或一次提问）为什么停
type AnalyzeEnd string

const (
	EndSubmitted       AnalyzeEnd = "submitted"        // 用交报告的工具交上了
	EndAnswered        AnalyzeEnd = "answered"         // 没有交报告的工具时：某轮不调工具，那段文字就是结果
	EndNoReport        AnalyzeEnd = "no_report"        // 有交报告的工具，模型只写文字没交，或轮次用尽没交
	EndReportRejected  AnalyzeEnd = "report_rejected"  // 交了，但每次都因参数不合格被退回
	EndOutputTruncated AnalyzeEnd = "output_truncated" // 这一轮的输出到了上限被截断：这一轮的工具不执行、报告不收
	EndContentFiltered AnalyzeEnd = "content_filter"   // 这一轮被安全审核拦下：这一轮的工具不执行、报告不收
	EndInputBudget     AnalyzeEnd = "input_budget"     // 下一轮的请求放不进模型的上下文窗口（总输入预算用尽），没有发
	EndModelError      AnalyzeEnd = "model_error"      // 调模型或读流出错（流没以完成或错误收尾也算），错误另行返回
)

// EndNoAnswer 提问：工具轮次用尽后模型仍只要调工具，或最后一轮没写文字，没有结论（调查不会出现，调查没交报告是 EndNoReport）
const EndNoAnswer AnalyzeEnd = "no_answer"

// AnalyzeEnds 调查的全部结束原因
var AnalyzeEnds = []AnalyzeEnd{EndSubmitted, EndAnswered, EndNoReport, EndReportRejected, EndOutputTruncated, EndContentFiltered, EndInputBudget, EndModelError}

// ChatEnds 提问正常收尾（发 done）时的结束原因：答完了 / 输出被截断 / 被安全审核拦下 / 没有结论。
// 出错（调模型失败、流没以完成收尾、超时、被停止）不在这里：发 error 分段，码见 ErrorCodes
var ChatEnds = []AnalyzeEnd{EndAnswered, EndOutputTruncated, EndContentFiltered, EndNoAnswer}

// endOfStop 一轮正常读完时，停止原因说明这一轮的输出不能用：返回对应的结束原因；能用返回空
func endOfStop(reason llm.FinishReason) AnalyzeEnd {
	switch reason {
	case llm.FinishLength:
		return EndOutputTruncated
	case llm.FinishContentFilter:
		return EndContentFiltered
	}
	return ""
}

// EndError 没交上（或没答完）时的错误：调用方据此记失败，错误码经 ErrorCode 取；交上了、答完了为 nil
func (r *AnalyzeResult) EndError() error {
	switch r.End {
	case EndSubmitted, EndAnswered:
		return nil
	case EndReportRejected:
		return &ReportRejectedError{Rejections: r.ReportRejections, Issues: r.LastReportIssues}
	case EndOutputTruncated:
		return ErrOutputTruncated
	case EndContentFiltered:
		return ErrContentFiltered
	case EndInputBudget:
		return ErrInputBudget
	case EndModelError:
		return errModelErrorEnd
	default:
		return fmt.Errorf("%w（已使用 %d tokens，执行了 %d 次工具调用）", ErrNoReport, r.InputTokens+r.OutputTokens, r.ToolCalls)
	}
}

// errModelErrorEnd 结束原因是出错、却没带错误（Analyze 出错时直接返回那个错误，正常走不到）
var errModelErrorEnd = fmt.Errorf("调用模型出错")

// inputBudget 已知上下文窗口时一次请求的输入能用多少 token：与对话同一个留给输出的比例（20%，至少 1000）
func inputBudget(contextWindow int) int {
	return contextWindow - NewContextManager(contextWindow).outputReserve
}

// estimateRequestTokens 一次请求的输入估多少 token：系统提示词、全部消息、工具定义（名字、说明、参数结构）
func estimateRequestTokens(req *llm.Request) int {
	n := estimateTokens(req.SystemPrompt)
	for i := range req.Messages {
		n += estimateMessageTokens(&req.Messages[i])
	}
	for _, td := range req.Tools {
		n += estimateTokens(td.Name) + estimateTokens(td.Description) + estimateTokens(string(td.Parameters)) + 10
	}
	return n
}

// overInputBudget 已知窗口且这次请求估出来放不下；窗口未知（0）时不限
func overInputBudget(contextWindow int, req *llm.Request) bool {
	return contextWindow > 0 && estimateRequestTokens(req) > inputBudget(contextWindow)
}

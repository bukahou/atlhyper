// atlhyper_master_v2/ai/errors.go
// AI 模块错误定义（上层用 errors.Is 识别，而不是匹配文案）
package ai

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/shared/aiops"
)

var (
	// ErrRoleNotAssigned 角色未分配 Provider（用户可在 AI 设置中修复）
	ErrRoleNotAssigned = errors.New("角色未分配 Provider")
	// ErrBudgetExhausted 角色预算已用尽且无可用的 fallback Provider
	ErrBudgetExhausted = errors.New("角色预算已用尽")
	// ErrConversationNotFound 会话不存在或不属于当前用户（两者不区分，避免借此探测别人的会话）
	ErrConversationNotFound = errors.New("对话不存在")
	// ErrEmptyMessage 既没有用户消息也没有要分析的告警
	ErrEmptyMessage = errors.New("消息为空")
	// ErrNoReport 深度分析结束时模型没有用交报告的工具交报告（只输出了文字或什么都没给）
	ErrNoReport = errors.New("模型没有交报告")
	// ErrReportRejected 模型交了报告，但每次都因参数不合格被退回，到收尾也没交上（也算 ErrNoReport）
	ErrReportRejected = errors.New("交的报告都被退回了")
	// ErrCooldown 同一起事件刚做完一次后台分析（冷却时间内），这次不调模型：后台分析自己的节流，不是模型出错
	ErrCooldown = errors.New("同一起事件刚分析过")
	// ErrBackgroundBusy 同时进行的后台分析已满，等空位等到了时限：后台分析自己的节流，不是模型出错
	ErrBackgroundBusy = errors.New("同时进行的后台分析已满")
	// ErrOutputTruncated 调查的某一轮输出到了上限被截断（这一轮的工具与报告都不算）
	ErrOutputTruncated = errors.New("模型的输出到了上限，被截断")
	// ErrContentFiltered 调查的某一轮被提供商的安全审核拦下（错误码与模型拒绝回答同一个）
	ErrContentFiltered = errors.New("模型的输出被安全审核拦下")
	// ErrInputBudget 调查的下一轮请求放不进模型的上下文窗口，没有发
	ErrInputBudget = errors.New("调查材料超出了模型的上下文窗口")
	// ErrKeyNeeded 没有密钥、地址又不是厂商的官方地址：不发请求，要在 AI 设置里补上密钥或去掉地址
	ErrKeyNeeded = errors.New("没有密钥时只能用厂商的官方地址，请补上密钥")
)

// CooldownError 同一起事件刚分析过：还要等多久（errors.Is 对 ErrCooldown 为真）
type CooldownError struct {
	Remaining time.Duration
}

func (e *CooldownError) Error() string {
	return fmt.Sprintf("请等待 %d 秒后再试", int(e.Remaining.Seconds())+1)
}

func (e *CooldownError) Is(target error) bool { return target == ErrCooldown }

// BudgetExhaustedError 额度用完：哪个用途、哪个周期、什么时候恢复（errors.Is 对 ErrBudgetExhausted 为真）
type BudgetExhaustedError struct {
	aiops.BudgetExhaustion
}

func (e *BudgetExhaustedError) Error() string { return ErrBudgetExhausted.Error() }

func (e *BudgetExhaustedError) Is(target error) bool { return target == ErrBudgetExhausted }

// ReportRejectedError 交了报告但每次都被退回：退回了几次、最后一次退回的各处（errors.Is 对 ErrReportRejected 与 ErrNoReport 都为真）
type ReportRejectedError struct {
	Rejections int
	Issues     []toolkit.ParamIssue
}

func (e *ReportRejectedError) Error() string {
	fields := make([]string, len(e.Issues))
	for i, is := range e.Issues {
		fields[i] = is.Field
	}
	return fmt.Sprintf("%v：退回了 %d 次，最后一次不合格的是 %s", ErrReportRejected, e.Rejections, strings.Join(fields, "、"))
}

func (e *ReportRejectedError) Is(target error) bool {
	return target == ErrReportRejected || target == ErrNoReport
}

// 错误码（网关响应、深度分析状态、对话流的错误分段共用；前端 i18n 按码给出可操作提示）
const (
	CodeRoleUnassigned  = "ai_role_unassigned"  // 去 AI 设置分配角色
	CodeBudgetExhausted = "ai_budget_exhausted" // 去 AI 设置调整预算
	CodeConfig          = "ai_config"           // 其他配置问题（客户端建不起来：提供商类型、地址、密钥格式）
	CodeAuth            = "ai_auth"             // 提供商拒绝了密钥或无权使用该模型（401 / 403）
	CodeRateLimited     = "ai_rate_limited"     // 提供商限流 / 配额用尽（429）
	CodeTimeout         = "ai_timeout"          // 超时
	CodeUnreachable     = "ai_unreachable"      // 连不上提供商（连接被拒、地址解析失败）
	CodeInterrupted     = "ai_interrupted"      // 回答在完成前中断（流没结束、连接中途断开）
	CodeRefused         = "ai_refused"          // 模型拒绝回答（安全审核）
	CodeBadRequest      = "ai_bad_request"      // 提供商拒绝了这次请求（其余 4xx：参数不对、上下文过长、模型不存在；多半是程序的问题，不是密钥）
	CodeUpstream        = "ai_upstream"         // 其余的模型调用失败（提供商自身出错等）
	CodeNoReport        = "ai_no_report"        // 深度分析结束时没有交报告（模型没调交报告的工具）
	CodeReportRejected  = "ai_report_rejected"  // 交了报告但每次都被退回，没交上
	CodeCooldown        = "ai_cooldown"         // 后台分析：同一起事件刚分析过，冷却时间内不再调模型
	CodeBackgroundBusy  = "ai_background_busy"  // 后台分析：同时进行的已满，没等到空位
	CodeOutputTruncated = "ai_output_truncated" // 调查：某一轮的输出到了上限被截断，这一轮不算
	CodeInputBudget     = "ai_input_budget"     // 调查：材料放不进模型的上下文窗口（总输入预算用尽）
)

// ErrorCodes 全部错误码（规格的 AIErrorCode 枚举与它一致，页面按码取说法；ErrorSummary 每个都有说法）
var ErrorCodes = []string{
	CodeRoleUnassigned, CodeBudgetExhausted, CodeConfig, CodeAuth, CodeRateLimited, CodeTimeout, CodeUnreachable,
	CodeInterrupted, CodeRefused, CodeBadRequest, CodeUpstream, CodeNoReport, CodeReportRejected, CodeCooldown,
	CodeBackgroundBusy, CodeOutputTruncated, CodeInputBudget,
}

// ErrorCode 把错误归为稳定的错误码；nil → ""。
// 模型调用失败按 llm.Classify 的类别细分（只看错误类型与状态码，⛔ 不看文字）
func ErrorCode(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, ErrRoleNotAssigned):
		return CodeRoleUnassigned
	case errors.Is(err, ErrBudgetExhausted):
		return CodeBudgetExhausted
	case errors.Is(err, ErrReportRejected):
		return CodeReportRejected
	case errors.Is(err, ErrNoReport):
		return CodeNoReport
	case errors.Is(err, ErrCooldown):
		return CodeCooldown
	case errors.Is(err, ErrBackgroundBusy):
		return CodeBackgroundBusy
	case errors.Is(err, ErrOutputTruncated):
		return CodeOutputTruncated
	case errors.Is(err, ErrInputBudget):
		return CodeInputBudget
	case errors.Is(err, ErrContentFiltered):
		return CodeRefused
	case errors.Is(err, ErrKeyNeeded):
		return CodeConfig
	}
	switch llm.Classify(err) {
	case llm.ErrKindAuth, llm.ErrKindForbidden:
		return CodeAuth
	case llm.ErrKindRateLimited:
		return CodeRateLimited
	case llm.ErrKindTimeout:
		return CodeTimeout
	case llm.ErrKindUnreachable:
		return CodeUnreachable
	case llm.ErrKindIncomplete, llm.ErrKindConnectionLost:
		return CodeInterrupted
	case llm.ErrKindRefused:
		return CodeRefused
	case llm.ErrKindBadRequest:
		return CodeBadRequest
	default:
		return CodeUpstream
	}
}

// configErrorCode 取 AI 配置 / 建客户端阶段的错误码：角色与预算问题照常细分，其余算配置问题
func configErrorCode(err error) string {
	switch code := ErrorCode(err); code {
	case CodeRoleUnassigned, CodeBudgetExhausted:
		return code
	default:
		return CodeConfig
	}
}

// ErrorSummary 错误码的简短中文说明（给模型的事件时间线里写「调查没有完成」的原因）：在 errorSummary 之外认得深度分析的两种
func ErrorSummary(code string) string {
	switch code {
	case CodeNoReport:
		return "模型没有交报告"
	case CodeReportRejected:
		return "交的报告都被退回"
	case CodeCooldown:
		return "同一起事件刚分析过"
	case CodeBackgroundBusy:
		return "同时进行的后台分析已满"
	case CodeOutputTruncated:
		return "模型的输出到了上限，被截断"
	case CodeInputBudget:
		return "调查材料超出了模型的上下文窗口"
	case CodeBadRequest:
		return "模型服务拒绝了这次请求（参数不对、上下文过长或模型不存在）"
	default:
		return errorSummary(code)
	}
}

// errorSummary 错误码对应的简短中文说明：对话错误分段的兜底文案、AI 设置页的提供商状态。
// 原始错误（可能含内部地址、响应体、请求 ID）只进日志
func errorSummary(code string) string {
	switch code {
	case CodeRoleUnassigned:
		return "AI 角色未分配提供商"
	case CodeBudgetExhausted:
		return "AI 角色预算已用尽"
	case CodeConfig:
		return "AI 配置有误（提供商类型、地址或密钥格式）"
	case CodeAuth:
		return "认证失败，请检查 API Key 与模型权限"
	case CodeRateLimited:
		return "请求频率或配额超限"
	case CodeTimeout:
		return "请求超时"
	case CodeUnreachable:
		return "连不上模型服务"
	case CodeInterrupted:
		return "回答在完成前中断了"
	case CodeRefused:
		return "模型拒绝回答这个请求"
	default:
		return "调用模型失败"
	}
}

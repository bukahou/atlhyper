package model

import "time"

// 「AI 应用」页的「按工具」一栏：每个工具在这段时间里调了几次、出错几次、多慢、结果多大、哪种用途在用、每次调查平均调几次。
// AtlHyper 自己的 AI（提问、深度分析、复盘）与别的服务的工具从链路里的 execute_tool 段来；经 MCP 的调用没有链路，从审计来。

// GenAIToolMCPUse Uses 里 MCP 那一种（外部 AI 客户端经 MCP 调的，不是某个服务的用途）
const GenAIToolMCPUse = "mcp"

// GenAIToolKind 这个工具是谁的
const (
	// GenAIToolCurrent AtlHyper 现在给 AI 用的工具（没被用过也列，次数 0）
	GenAIToolCurrent = "current"
	// GenAIToolReport AtlHyper 交报告用的（模型把报告交回来，不是查东西的工具；不参与增减）
	GenAIToolReport = "report"
	// GenAIToolOther 别的服务的工具，或 AtlHyper 已经去掉、改了名的
	GenAIToolOther = "other"
)

// 链路里的工具明细有没有（GenAITools.Traces）：没有 ≠ 没调过
const (
	GenAIToolTracesOK = "ok"
	// GenAIToolTracesNone 最近 7 天没有 AtlHyper 自己调大模型的链路：对话与调查里调了几次不知道（没调过、或链路没导出来）
	GenAIToolTracesNone = "none"
	// GenAIToolTracesOutdated Agent 是旧版，不带每次工具的明细：升级 Agent 之后才有
	GenAIToolTracesOutdated = "agent_outdated"
)

// GenAIToolErrorCount 一种失败类别几次；Returned = 没执行、把原因退回给模型改了再来（设计里的一步，不是工具坏了）
type GenAIToolErrorCount struct {
	Code     string `json:"code"`
	Count    int    `json:"count"`
	Returned bool   `json:"returned"`
}

// GenAIToolUseCount 哪种用途调了几次；Use.Key 为 GenAIToolMCPUse 的是经 MCP 调的
type GenAIToolUseCount struct {
	Use   GenAIUse `json:"use"`
	Calls int      `json:"calls"`
}

// GenAIToolItem 「按工具」表的一行
type GenAIToolItem struct {
	Name        string `json:"name"`
	Service     string `json:"service"`
	Namespace   string `json:"namespace"`
	Environment string `json:"environment"`
	Kind        string `json:"kind"` // GenAITool*
	// MCP 现在开放给 MCP
	MCP   bool `json:"mcp"`
	Calls int  `json:"calls"`
	// Errors 失败的几次（多的在前）；ErrorCount 合计
	Errors     []GenAIToolErrorCount `json:"errors"`
	ErrorCount int                   `json:"errorCount"`
	// P50Ms / P95Ms 没调过时为 null
	P50Ms *float64 `json:"p50Ms"`
	P95Ms *float64 `json:"p95Ms"`
	// AvgResultChars 成功的几次交给模型的结果平均多少个字符；没记下大小（没调过、别的服务、旧版主控）时为 null
	AvgResultChars *int64              `json:"avgResultChars"`
	Uses           []GenAIToolUseCount `json:"uses"` // 多的在前
	// PerInvestigation 每次调查平均调几次：调查里调的次数 ÷ 这个服务会调工具的那几种用途这段时间一共几次（Investigations）；
	// 没有调查时为 null。UsedIn 其中几次用到了它。经 MCP 调的不算在内
	PerInvestigation *float64 `json:"perInvestigation"`
	Investigations   int      `json:"investigations"`
	UsedIn           int      `json:"usedIn"`
}

// GenAIReusedConclusions 这段时间里自动深度分析沿用上一份结论、没有再做的：几次、按上一份各用了多少 token 合计
type GenAIReusedConclusions struct {
	Count  int   `json:"count"`
	Tokens int64 `json:"tokens"`
}

// GenAITools 「按工具」一栏
type GenAITools struct {
	Items []GenAIToolItem `json:"items"` // 用过的，用得多的在前
	// Unused 这段时间一次都没用过的（AtlHyper 现在的工具；筛了别的服务时没有）
	Unused []GenAIToolItem `json:"unused"`
	Traces string          `json:"traces"` // GenAIToolTraces*
	// MCPCounted 经 MCP 的调用算进来了；false = 筛了别的服务或某个模型（不算）、或审计没读到（MCPUnavailable）
	MCPCounted     bool `json:"mcpCounted"`
	MCPUnavailable bool `json:"mcpUnavailable"`
	// ReusedConclusions 筛了别的服务或模型、没读到时为 null
	ReusedConclusions *GenAIReusedConclusions `json:"reusedConclusions"`
}

// GenAIOwnTool AtlHyper 自己的一个工具：名字、是不是交报告用的、现在开不开放给 MCP
type GenAIOwnTool struct {
	Name   string
	Report bool
	MCP    bool
}

// GenAIMCPCall 经 MCP 的几次调用：同一个工具、同一种结果（ErrorType 与链路的 error.type 同一套，空串 = 成功）、同样耗时
type GenAIMCPCall struct {
	Tool        string
	ErrorType   string
	DurationMs  int64
	Count       int
	ResultChars int64
	Sized       int
}

// GenAIOwnQuery 从库里读 AtlHyper 自己的那几样时的范围
type GenAIOwnQuery struct {
	ClusterID string
	From, To  time.Time
}

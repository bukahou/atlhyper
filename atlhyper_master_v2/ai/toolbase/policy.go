package toolbase

import (
	"time"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/model_v3/command"
)

// channelPolicy 一个通道的规则：上限、放不放行写效果、留不留、审计记什么、指令历史记什么来源
type channelPolicy struct {
	// ceiling 敏感上限：命中的用法的档超过它就不执行
	ceiling toolkit.Sensitivity
	// writes 放行写效果的工具（会再调大模型、写报告的）；不放行时清单里没有、调用按没注册拒绝
	writes bool
	// persists 结果会存进库（对话、调查步骤）；不存的通道留存一律「不存」
	persists bool
	// auditEvery 每次调用都记审计（MCP，外部客户端）；否则只记内容档以上与被拒的
	auditEvery bool
	// historySource 指令历史里记的来源
	historySource string
	audit         auditStyle
}

// auditStyle 审计行里固定的几项
type auditStyle struct {
	source, action, resource, method string
}

var (
	aiAudit  = auditStyle{source: "ai", action: "read", resource: "ai_tool", method: "AI"}
	mcpAudit = auditStyle{source: "mcp", action: "execute", resource: "mcp_tool", method: "MCP"}
)

// channels 通道表：判断只在这一处。
// 四个通道的上限都是内容档：凭据档（容器日志、ConfigMap 内容）一律不交给 AI、不经 MCP；内容档按调用者的权限。
// MCP 不另设上限：服务账号几级就读到几级
var channels = map[Channel]channelPolicy{
	ChannelChat:       {ceiling: toolkit.S1Content, writes: true, persists: true, historySource: command.SourceAI, audit: aiAudit},
	ChannelAnalysis:   {ceiling: toolkit.S1Content, persists: true, historySource: command.SourceAI, audit: aiAudit},
	ChannelPostmortem: {ceiling: toolkit.S1Content, persists: true, historySource: command.SourceAI, audit: aiAudit},
	ChannelMCP:        {ceiling: toolkit.S1Content, auditEvery: true, historySource: "mcp", audit: mcpAudit},
}

// unknownChannel 没登记的通道：失败即关 —— 上限按形状档、不放行写、不存、每次都记审计
var unknownChannel = channelPolicy{ceiling: toolkit.S0Shape, auditEvery: true, historySource: command.SourceAI, audit: aiAudit}

func policyOf(ch Channel) channelPolicy {
	if p, ok := channels[ch]; ok {
		return p
	}
	return unknownChannel
}

// retentionFor 按档定留存（只此一处）：形状随对话；内容到期清原文；凭据只存占位；不存的通道一律不存
func retentionFor(p channelPolicy, s toolkit.Sensitivity, contentRetention time.Duration) Retention {
	if !p.persists {
		return Retention{}
	}
	switch s {
	case toolkit.S0Shape:
		return Retention{Store: true}
	case toolkit.S1Content:
		return Retention{Store: true, Expires: contentRetention}
	}
	return Retention{} // 凭据档与认不出的档：只存占位
}

// audited 这次调用记不记审计：MCP 每次都记；其余只记内容档以上（含被拦的凭据档）与被拒的
func audited(p channelPolicy, s toolkit.Sensitivity, denied bool) bool {
	return p.auditEvery || denied || s >= toolkit.S1Content
}

// atlhyper_master_v2/model/aiops_investigation.go
// 事件的调查结果（GET /api/v2/aiops/incidents/{id}/investigation）。
// 结论的结构只在这里定义一处：分析时交报告工具 submit_report 的参数 schema 也由它生成
package model

import (
	"AtlHyper/atlhyper_master_v2/ai/budget"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/model_v3/command"
)

// 调查的状态
const (
	InvestigationRunning = "running" // 正在查，或排着队等着查（queuedBehind > 0）
	InvestigationDone    = "done"
	InvestigationFailed  = "failed" // 带 errorCode
	InvestigationNone    = "none"   // 还没查过（AI 没开、事件没到触发严重度、额度用完等，额度用完时带 budgetSkip）
)

// 原因查到哪一步（事件详情的 investigationState）：found / partial / unclear 由结论定（InvestigationFindings.Conclusion）
const (
	InvestigationStateNone = InvestigationNone
	// InvestigationStateQuick 没有深入查过，只有自动写的初步看法（只在 IncidentCause 里用）
	InvestigationStateQuick = "quick"
	// InvestigationStateQuickUnclear 同上，但那时手上的数还看不出最可能是什么
	InvestigationStateQuickUnclear = "quick_unclear"

	InvestigationStateRunning = InvestigationRunning
	InvestigationStateFailed  = InvestigationFailed
	InvestigationStateFound   = "found"   // 查清了
	InvestigationStatePartial = "partial" // 查清了直接原因，根本原因还不确定
	InvestigationStateUnclear = "unclear" // 查完了但没查清：把握低于 InvestigationWhyMinConfidence
)

// InvestigationFindings 结构化结论
type InvestigationFindings struct {
	Summary string `json:"summary" jsonschema:"一两句话的事件总结"`
	// Causes 直接原因与根本原因；以前存的报告没有（只有 RootCause 那一段话）
	Causes *InvestigationCauses `json:"causes,omitempty" jsonschema:"原因：直接原因与根本原因分开写，各给各的把握；正文里写「类型 名字」"`
	// RootCause 原因写成的一段话，一直都有：分两栏的报告由后端收下时按 Causes 拼好（⛔ 不由模型填），以前的报告就是模型写的那一句
	RootCause InvestigationRoot    `json:"rootCause"`
	Confirmed []InvestigationPoint `json:"confirmed" jsonschema:"证实了的判断，每条带依据（查到的数据）"`
	RuledOut  []InvestigationPoint `json:"ruledOut" jsonschema:"排除了的可能，每条带依据"`
	Open      []InvestigationPoint `json:"open" jsonschema:"还不确定的，每条说明缺什么、怎么验证"`
	// Confidence 对根本原因的把握，0 到 1；分两栏的报告由后端照 Causes.Root 填（⛔ 不由模型填）
	Confidence float64 `json:"confidence"`
	// 代码三栏：判断是应用自身的问题时给；以前存的报告没有（不显示）
	InvestigationCodeColumns
	// CodeOrigin 新引入还是旧问题：⛔ 不由模型填，交报告时由后端把这一次调查里后端定位的判断原样存进来
	CodeOrigin *InvestigationCodeOrigin `json:"codeOrigin,omitempty"`
}

// WellFounded 有依据、把握高：有证实了的判断，对根因的把握不低于 PlanAutoMinConfidence。
// 方案自动执行的「动作有依据」与自动深度分析沿用上一份结论用同一个判断
func (f InvestigationFindings) WellFounded() bool {
	return len(f.Confirmed) > 0 && f.Confidence >= PlanAutoMinConfidence
}

// InvestigationCodeColumns 报告里的代码位置与修改建议两栏（模型另用一个工具交，后端核对后并进报告；JSON 里与结论的其他栏平级）
type InvestigationCodeColumns struct {
	CodeLocations []InvestigationCodeLocation `json:"codeLocations,omitempty" jsonschema:"出错的代码位置（判断是应用自身的问题时给；没有就交空数组）"`
	CodeFixes     []InvestigationCodeFix      `json:"codeFixes,omitempty" jsonschema:"代码修改建议：改哪个文件哪几行、怎么改、为什么（没有就交空数组）"`
}

// 代码位置的角色（InvestigationCodeLocation.Role）
const (
	CodeRoleErrorSite = "error_site" // 出错的地方
	CodeRoleCaller    = "caller"     // 调用方
	CodeRoleCause     = "cause"      // 真正的原因所在
	CodeRoleConfig    = "config"     // 配置
)

// CodeLocationRoles 代码位置的角色（schema 的枚举与校验共用）
var CodeLocationRoles = []string{CodeRoleErrorSite, CodeRoleCaller, CodeRoleCause, CodeRoleConfig}

// InvestigationCodeLocation 一处出错的代码位置（模型交，后端按结构校验；revision 与 url 由后端补）
type InvestigationCodeLocation struct {
	Repo      string `json:"repo" jsonschema:"仓库全名 owner/repo：这起事件里某个服务的代码来源，或这一次调查读过的仓库"`
	Revision  string `json:"revision,omitempty" jsonschema:"提交号（7–40 位）；不给 = 上下文里后端定位用的、或这一次读过的那个提交"`
	Path      string `json:"path" jsonschema:"仓库里的路径"`
	StartLine int    `json:"startLine" jsonschema:"起始行（1 起）"`
	EndLine   int    `json:"endLine" jsonschema:"结束行（含；不小于 startLine）"`
	Role      string `json:"role" jsonschema:"这一处是什么"`
	Statement string `json:"statement" jsonschema:"这里发生了什么"`
	Basis     string `json:"basis" jsonschema:"依据：查到了什么（写成读得懂的话，不写工具名）"`
	// URL 这几行在代码托管上的页面（后端按校验后的完整提交号补；模型交的不用）
	URL string `json:"url,omitempty"`
}

// InvestigationCodeFix 一条代码修改建议：文字 + 不超过几十行的建议写法（页面标明「建议，未编译未测试」）；⛔ 不是补丁
type InvestigationCodeFix struct {
	Key        string `json:"key" jsonschema:"这条建议的短标识（英文小写字母、数字与短横线）"`
	Repo       string `json:"repo" jsonschema:"仓库全名 owner/repo（同代码位置的规则）"`
	Path       string `json:"path" jsonschema:"要改的文件"`
	StartLine  int    `json:"startLine" jsonschema:"要改的起始行（按上下文里后端定位用的、或这一次读过的那个提交）"`
	EndLine    int    `json:"endLine" jsonschema:"要改的结束行（含）"`
	Title      string `json:"title" jsonschema:"改什么，一句话"`
	Rationale  string `json:"rationale" jsonschema:"为什么、预期效果、风险"`
	Suggestion string `json:"suggestion,omitempty" jsonschema:"建议的写法（只写要改的那几行代码，不写成补丁格式）"`
	// Revision / URL 行号按的哪个提交、这几行的页面（后端补；模型交的不用）
	Revision string `json:"revision,omitempty"`
	URL      string `json:"url,omitempty"`
}

// InvestigationCodeOrigin 交报告时后端存下的新引入还是旧问题（这一次调查上下文里后端定位的那一种错误）
type InvestigationCodeOrigin struct {
	Fingerprint string `json:"fingerprint"`
	Namespace   string `json:"namespace"`
	Service     string `json:"service"`
	Environment string `json:"environment"`
	// LocatedAt 后端定位的时刻（UTC RFC 3339）
	LocatedAt string            `json:"locatedAt"`
	Source    CodeSourceRef     `json:"source"`
	Primary   *ErrorCodePrimary `json:"primary"`
	Origin    CodeOrigin        `json:"origin"`
}

// InvestigationRoot 原因写成的一段话（直接原因与根本原因都在里面），与原因所在的实体
type InvestigationRoot struct {
	Statement string `json:"statement"`
	EntityKey string `json:"entityKey,omitempty"`
}

// InvestigationPoint 一条判断
type InvestigationPoint struct {
	Statement string `json:"statement" jsonschema:"判断本身"`
	Basis     string `json:"basis" jsonschema:"依据：查到了什么数据，写成读得懂的话（如「最近 1 小时重启了 13 次，都是内存超限被终止」），不写工具名、字段名、实体键"`
	EntityKey string `json:"entityKey,omitempty" jsonschema:"涉及的实体键 namespace/type/name（有时给；只填在这里，不写进 statement 与 basis）"`
	// Key 这条判断的标识：同一个判断在一份报告里只用一个标识、只放进一栏（交报告时按它查互斥）；以前存的报告没有
	Key string `json:"key,omitempty" jsonschema:"这条判断的短标识（英文小写字母、数字与短横线，如 oom-kill、recent-deploy）；同一个判断在整份报告里只用一个标识、只放进证实了 / 排除了 / 还不确定其中一栏"`
}

// InvestigationProposal 下一步的具体改动（还不执行，由人决定）
type InvestigationProposal struct {
	Title     string `json:"title" jsonschema:"改什么，一句话"`
	Rationale string `json:"rationale" jsonschema:"为什么这么改、预期效果"`
	Command   string `json:"command,omitempty" jsonschema:"具体的命令或配置改动（如 kubectl 命令）"`
	// Change 能直接执行的改动（可选）：给了以后怎么处理按档位（HandlingAt）：只留在报告里、建成待批准的方案，或白名单里的直接执行
	Change *PlanChange `json:"change,omitempty" jsonschema:"能直接执行的改动（可选；改动类型与对象类型见 kind、target.kind 的可选值，各类型要填的字段见字段说明）"`
}

// InvestigationQuickLook 给页面看的初步看法（QuickLookFindings）；以前存的没有结构，只有 Text
type InvestigationQuickLook struct {
	At      string   `json:"at"`      // 按几点的情况写的（RFC 3339）
	Verdict string   `json:"verdict"` // QuickLook* 常量；以前存的为空串
	Likely  string   `json:"likely"`
	Basis   []string `json:"basis"`
	Missing string   `json:"missing"`
	Text    string   `json:"text"` // 以前存的原文（Markdown）；有结构的为空串
}

// IncidentInvestigation 一起事件最近一次调查
type IncidentInvestigation struct {
	Status string `json:"status"`
	// QuickLook 还没有深入查的结论时，这一轮里自动写的初步看法；没写过、有结论时为 null
	QuickLook *InvestigationQuickLook `json:"quickLook"`
	ErrorCode string                  `json:"errorCode"` // status = failed 时：ai 的错误分类；其余为空串
	// ReportID 最近一份分析报告；status = none 或还没写出报告时为 0
	ReportID   int64  `json:"reportId"`
	StartedAt  string `json:"startedAt"` // 正在查时是开始时刻，查完是报告时刻；status = none 时为空串
	Trigger    string `json:"trigger"`
	DurationMs int64  `json:"durationMs"`
	// Structured 模型交了结构化报告；false 时只有 summary 与 rootCause.statement（旧报告的文字）。结构化的里面，原因分两栏的带 findings.causes，更早的没有
	Structured bool                    `json:"structured"`
	Findings   InvestigationFindings   `json:"findings"`
	Proposals  []InvestigationProposal `json:"proposals"`
	Steps      []InvestigationStep     `json:"steps"`
	Model      string                  `json:"model"`
	TokensIn   int                     `json:"tokensIn"`
	TokensOut  int                     `json:"tokensOut"`
	// RequestedBy 这一次是谁发起的（自动触发与还没查过为空串）；Note 这一次带的补充说明（没有为空串）
	RequestedBy string `json:"requestedBy"`
	Note        string `json:"note"`
	// NoteMaxLength 补充说明最多几个字（页面的输入框按它限）
	NoteMaxLength int `json:"noteMaxLength"`
	// History 同一事件以前的几次深度分析（新的在前，不含正在显示的这一次；最多 InvestigationHistoryMax 份）
	History []InvestigationHistoryItem `json:"history"`
	// ReportRejections 交的报告被退回了几次（errorCode = ai_report_rejected 时大于 0，其余为 0）
	ReportRejections int `json:"reportRejections"`
	// RejectedParts 最后一次被退回时不合格的栏（enricher 的 Section*）；其余为空数组
	RejectedParts []string `json:"rejectedParts"`
	// LastFailure 在显示的这份结论之后又查了一次、没查完（status = done 时才可能有）：结论仍是这一份，失败的那一次写在这里；没有为 null
	LastFailure *InvestigationFailure `json:"lastFailure"`
	// Rejections status = failed 且报告都被退回、各步已不在（重启后）时：随没查完那一条存下的被退回各处；其余为空数组。
	// 原因（detail）按读调查结论的权限给
	Rejections []aiops.InvestigationRejectedPoint `json:"rejections"`
	// RejectedAt 被退回的各处在下面哪里看得到：steps = 各步里（交报告那几步），rejections = 上面的 Rejections，空串 = 看不到（页面据此决定原因那句话指不指向下面）
	RejectedAt string `json:"rejectedAt"`
	// BudgetSkip status = none 时：自动调查因深度分析的额度用完没有调用（时间线里记的最近那一条：哪个用途、每天 / 每月、哪一项、
	// 什么时候恢复）；其余为 null
	BudgetSkip *budget.Exhaustion `json:"budgetSkip"`
	// QueuedBehind status = running 时：还没开始、在排队——自动调查同时最多查这么多起，等前面的查完（人点一次就马上查）；已经开始与其余为 0
	QueuedBehind int `json:"queuedBehind"`
	// GroupJoinedAfter 这一起是一组的代表、显示的这份结论之后又有几起加入这一组（没有自动重查或重查没做成时页面标「可能过时」）；其余为 0
	GroupJoinedAfter int `json:"groupJoinedAfter"`
	// AdviceStatus 这份结论里的建议（含方案）现在还适不适用（Advice* 常量）：current = 照常；recovered / closed / earlier_round =
	// 建议按 evidenceAt 那时的情况写的，之后事件进入了恢复观察 / 已关闭 / 又开始了新的一轮，现在可能不再适用。没有结论（还没查、正在查、没查完）时为空串
	AdviceStatus string `json:"adviceStatus"`
	// Conclusion status = done 时查清了没有（InvestigationState* 的 found / partial / unclear）；其余为空串
	Conclusion string `json:"conclusion"`
	// Moments status = done 时来龙去脉的几个时刻：事件自己的（同详情的 moments），定位到代码时前面加上写那几行的提交与上线；其余为空数组
	Moments []aiops.IncidentMoment `json:"moments"`
	// AdviceChangedAt adviceStatus 不是 current 时：事件从什么时候起不在写建议时的阶段（进入恢复观察 / 关闭 / 这一轮开始）；其余为空串
	AdviceChangedAt string `json:"adviceChangedAt"`
	// EvidenceAt status = done 时：这份结论按几点的情况查的（开始取证据的时刻，RFC 3339）；其余为空串。adviceStatus 按它对照，不按写完的时刻
	EvidenceAt string `json:"evidenceAt"`
	// Outdated 查的时候事件已变了（ReportOutdated*）：没有据此作废或建方案；没变为空串
	Outdated string `json:"outdated"`
}

// 调查结论里的建议现在还适不适用（IncidentInvestigation.AdviceStatus）
const (
	AdviceCurrent      = "current"
	AdviceRecovered    = "recovered"
	AdviceClosed       = "closed"
	AdviceEarlierRound = "earlier_round"
)

// 调查跑着的时候事件变了：报告存下时事件已不是取证据那时的样子（IncidentInvestigation.Outdated）。结论照看，没有据此作废或建方案
const (
	ReportOutdatedRecovered = "recovered" // 那之后事件恢复了（进入恢复观察或已关闭）
	ReportOutdatedRecurred  = "recurred"  // 那之后又开始了新的一轮
)

// InvestigationFailure 没查完的那一次（从事件时间线里 investigation_failed 那一条读，重启不丢）
type InvestigationFailure struct {
	ErrorCode string `json:"errorCode"` // ai 的错误分类
	StartedAt string `json:"startedAt"`
	// RequestedBy 谁发起的（自动触发为空串）；Note 这一次带的补充说明（没有为空串）
	RequestedBy      string   `json:"requestedBy"`
	Note             string   `json:"note"`
	ReportRejections int      `json:"reportRejections"`
	RejectedParts    []string `json:"rejectedParts"`
	// Rejections 报告都被退回时，每一次交报告被退回的各处；其余为空数组（原因按读调查结论的权限给）
	Rejections []aiops.InvestigationRejectedPoint `json:"rejections"`
}

// 被退回的各处在调查结果里哪里看得到（IncidentInvestigation.RejectedAt）
const (
	RejectedAtSteps = "steps"      // 各步里（没重启，这一次的各步还在）
	RejectedAtList  = "rejections" // Rejections（各步已不在，读随没查完那一条存下的）
	RejectedAtNone  = ""           // 看不到（不是因为报告被退回，或旧记录没存）
)

// InvestigationPermission 读调查结论（大模型写的根因与判断）要的权限：网页的调查接口、事件证据里引用的结论、
// AI 与 MCP 工具里的结论字段都认它这一份（与网关的权限名同一个字符串，见 gateway 的对照测试）
const InvestigationPermission = "ai.analyze"

// InvestigationHistoryMax 调查结果里最多带几份以前的深度分析
const InvestigationHistoryMax = 10

// InvestigationHistoryItem 以前的一次深度分析（只给结论的概要）
type InvestigationHistoryItem struct {
	ReportID    int64   `json:"reportId"`
	StartedAt   string  `json:"startedAt"` // 报告时刻（RFC 3339）
	Trigger     string  `json:"trigger"`
	RequestedBy string  `json:"requestedBy"`
	Note        string  `json:"note"`
	RootCause   string  `json:"rootCause"`  // 原因写成的一段话（同 InvestigationFindings.RootCause）
	Confidence  float64 `json:"confidence"` // 对根本原因的把握（0–1）；旧的文字报告为 0
	// Lead 原因分两栏的：列表里用的那一句与它是哪一样；以前只有一段话的没有
	Lead       *InvestigationLead `json:"lead,omitempty"`
	Structured bool               `json:"structured"`
	Outdated   string             `json:"outdated"` // 查的时候事件已变了（ReportOutdated*）；没变为空串
}

// InvestigationStep 调查的一步（调了哪个工具、看到了什么的摘要）
type InvestigationStep struct {
	Round int    `json:"round"`
	Tool  string `json:"tool"`
	// Target 这一步看的是什么对象（命名空间/名字）；没有对象时为空串
	Target  string `json:"target"`
	Summary string `json:"summary"`
	// Withheld 摘要没给出来的原因（凭据档没存、看的人权限不够、过了保留期）；照常给时为 null
	Withheld *AIToolWithheld `json:"withheld"`
	// Changes 交报告那一步交上去的改动（各条建议的 change）；别的步为空数组
	Changes []InvestigationSubmittedChange `json:"changes"`
	// Rejections 这一步因参数不合格被退回的各处（交报告被退回时）；没退回为空数组
	Rejections []InvestigationRejection `json:"rejections"`
	// Redacted 结果交给 AI 之前兜底换成占位的疑似凭据处数（类别只进审计与指标）；没换为 0
	Redacted int `json:"redacted"`
	// Narrowed 结果按共用名单去掉了什么（日志属性、对象字段、系统命名空间的行）；什么也没去掉为 null
	Narrowed *command.Narrowing `json:"narrowed"`
}

// InvestigationSubmittedChange 交报告时一条建议里的改动
type InvestigationSubmittedChange struct {
	Proposal int    `json:"proposal"` // 第几条建议（从 0 数，与退回说明里 proposals[i] 的 i 相同）
	Change   string `json:"change"`   // 交上去的改动，原样 JSON（压成一行、限长）
}

// InvestigationRejection 被退回的一处
type InvestigationRejection struct {
	Field    string `json:"field"`    // 在交上去的参数里的位置，如 proposals[0].change.limits.memory
	Category string `json:"category"` // schema / too_long / empty / too_many / out_of_range / invalid_value
	Detail   string `json:"detail"`   // 为什么不行（回给模型的那句话）
}

// Package toolbase AI 工具的底座：对话、深度分析、复盘起草、MCP 调工具的唯一入口（Facade）。
//
// 固定流程只在这一处：权限 → 敏感上限 → 执行（带下发者）→ 审计 → 留存策略。
// 工具的定义（名称、参数、用法表：权限 × 数据档）在 investigate/ai/toolkit；各入口只调 Base，⛔ 不各自做权限、审计与留存。
// 本包不碰数据库：审计经 AuditSink 交出（由装配方注入）。
package toolbase

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/investigate/llm"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/scrub"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/command"
)

// Channel 工具结果交给谁。上限、留存、审计按它查通道表（policy.go），⛔ 不在调用方另写
type Channel string

const (
	ChannelChat       Channel = "chat"       // 页面里的 AI 对话：结果给模型，也流给页面、存进对话
	ChannelAnalysis   Channel = "analysis"   // 深度分析：结果给模型，摘要存进调查步骤
	ChannelPostmortem Channel = "postmortem" // 复盘起草：结果给模型
	ChannelMCP        Channel = "mcp"        // 外部 AI 客户端：结果经 MCP 交出，不落库
)

// ActorKind 这次调用替谁做
type ActorKind string

const (
	ActorUser           ActorKind = "user"            // 页面上的人（对话、手动发起的分析与复盘）
	ActorServiceAccount ActorKind = "service_account" // MCP 令牌所属的服务账号
	ActorSystem         ActorKind = "system"          // AtlHyper 自己（自动触发的分析与复盘）
)

// SystemName AtlHyper 自己在审计里的用户名
const SystemName = database.SystemName

// Actor 下发者：审计、指令历史、Agent 执行记录里的「谁」
type Actor struct {
	Kind   ActorKind
	UserID int64  // 用户或服务账号的 id；system 为 0
	Name   string // 审计里的用户名；system 为 SystemName
	Level  int    // 调用时的等级（审计里的 Role）；system 记它被授权的那一级
}

// SystemActor AtlHyper 自己（自动触发）：按被授权的那一级记
func SystemActor(level int) Actor {
	return Actor{Kind: ActorSystem, Name: SystemName, Level: level}
}

// UserActor 页面上的人；userID 为 0（没有识别出发起人）时按 AtlHyper 自己记
func UserActor(userID int64, name string, level int) Actor {
	if userID == 0 {
		return SystemActor(level)
	}
	return Actor{Kind: ActorUser, UserID: userID, Name: name, Level: level}
}

// Origin 调用从哪来（审计里的地址与客户端；只有 MCP 有）
type Origin struct {
	IP        string
	UserAgent string
}

// Caller 一次调用的调用方
type Caller struct {
	Actor   Actor
	Channel Channel
	// Allow 按谁的权限执行：对话 = 本人当前等级；分析 / 复盘 = 报告读者那一级；MCP = 账号当前等级。nil 一律拒绝
	Allow toolkit.PermissionCheck
	// Only 这个调用方只能用这些工具（允许名单，如 MCP 的开放名单）：清单只在名单里取、名单外的按没注册拒绝；nil = 不另限
	Only []string
	// Via 经由什么：conv:<id> / incident:<id> / token:<id>（审计与下发者里写）
	Via string
	// About 这一次会话所在的对象：分析 / 复盘 = 那起事件；对话与 MCP 为 nil。调用自己的参数里没写对象时（如按链路编号查日志），
	// 审计的「对象」记它
	About *toolkit.Ref
	// ResultLimit 交给模型 / 客户端的字符上限（0 = 不截，由调用方自己截）
	ResultLimit int
	// TimeZone 交给模型的结果里的时间换到哪个时区（modeltime.Localize）：对话 = 提问人的时区，分析 / 复盘 = 显示时区；
	// nil = 原样（MCP：客户端自己按 UTC 读）
	TimeZone *time.Location
	Origin   Origin
	// Run 这一次调查里各次调用共用的东西（读代码的调用上限等）：深度分析、复盘起草每次一份，对话每轮提问一份；nil = 各次调用各算各的
	Run *toolkit.Run
}

// lists 允许名单里有没有这个工具（没有名单 = 都有）
func (c Caller) lists(name string) bool {
	return c.Only == nil || slices.Contains(c.Only, name)
}

// Call 模型（或 MCP 客户端）发起的一次调用
type Call struct {
	ClusterID string
	CallID    string
	Name      string
	Params    string // JSON
}

// Result 一次成功调用的结果
type Result struct {
	ForModel string // 交给模型 / 客户端的文本（带图的结果只有给模型的那一句）；超过 ResultLimit 已截断
	// Record 调查步骤只存这一句（工具用 toolkit.WithRecord 给的，如读代码时的仓库、提交、路径、行段）；空 = 照 ForModel 存
	Record string
	// ToStore 库里存的那一份与给模型的不同时才有（工具用 toolkit.WithStored 给的，如去掉了容器日志的）；空 = 照 ForModel 存
	ToStore   string
	Truncated bool            // 超过 ResultLimit 被截断
	Figure    json.RawMessage // 给人看的图（只对话用；不交给模型）
	Refs      []toolkit.Ref   // 这次调用查过的对象（回答旁「引用的数据」）
	Access    toolkit.Access  // 这次调用实际命中的权限与档
	Label     string          // 命中的用法的稳定键
	Keep      Retention       // 留存策略：调用方照它存，⛔ 不自己判断
	// Redactions 出口兜底换掉了几处疑似凭据、各是哪类（只计数，⛔ 不含原文）；没换为 nil
	Redactions []scrub.Count
	// Narrowed 经 Agent 的结果按共用名单去掉了什么（Agent 报的与 Master 再收窄的合计；只计数）
	Narrowed command.Narrowing
}

// Stored 交回调用方存下的样子（Keep.Store = false 时内容为空、带占位）
func (r *Result) Stored(createdAt time.Time) Stored {
	if !r.Keep.Store {
		return Stored{Access: r.Access, Label: r.Label, CreatedAt: createdAt, Redactions: r.Redactions, Narrowed: r.Narrowed,
			Withheld: &Withheld{Reason: WithheldSensitivity, Label: r.Label}}
	}
	content := r.ForModel
	if r.ToStore != "" {
		content = r.ToStore
	}
	return Stored{Content: content, Figure: r.Figure, Access: r.Access, Label: r.Label, CreatedAt: createdAt, Redactions: r.Redactions, Narrowed: r.Narrowed}
}

// Base 工具底座（对外唯一入口）
type Base interface {
	// Definitions 给模型的工具清单 = 已注册 ∩ 调用者的允许名单 ∩ 这个通道放行的效果 ∩ 调用者看得见 ∩ 至少一种用法不超过通道上限（按注册顺序）；
	// 说明里点名的别的工具都在这份清单上
	Definitions(caller Caller) []llm.ToolDefinition
	// Invoke 执行一次调用：权限 → 敏感上限 → 执行 → 审计 → 留存策略。
	// 失败按类型返回：toolkit.ErrUnknownTool / ErrInvalidParams / ErrPermissionDenied / ErrWithheld（*WithheldError）/ 执行错误
	Invoke(ctx context.Context, caller Caller, call Call) (*Result, error)
	// View 读回一条存下的结果：按当前权限、保留期裁剪（对话消息、续聊回放给模型、调查步骤共用一份规则）
	View(stored Stored, allow toolkit.PermissionCheck, now time.Time) Stored
}

// WithheldReason 没交出去的原因（定义在 model，接口与页面共用）
type WithheldReason = model.AIToolWithheldReason

const (
	WithheldCeiling     = model.AIToolWithheldCeiling     // 档超过这个通道的上限：没有执行，内容没交给 AI
	WithheldSensitivity = model.AIToolWithheldSensitivity // 正文不保存（凭据档，或容器日志这类只交给同步等待方的）：AI 读到了，库里只留占位
	WithheldPermission  = model.AIToolWithheldPermission  // 读回时当前权限不够（只在读回时算，不存）
	WithheldExpired     = model.AIToolWithheldExpired     // 过了保留期，原文已清
)

// Withheld 没交出去的说明（随结果存、随接口下发）
type Withheld = model.AIToolWithheld

// WithheldError Invoke 因敏感上限没执行时返回它（Reason = ceiling）
type WithheldError struct {
	Withheld
	// Access 被拦下的那种用法要的权限与档（调用方存占位时记它）
	Access toolkit.Access
	// Instead 替代办法（用法表里写的，交给模型）
	Instead string
}

// ErrWithheld 这部分内容不交给 AI（WithheldError.Unwrap() 返回它）
var ErrWithheld = errors.New("这部分内容不交给 AI")

// Error 交给模型（与 MCP 客户端）的话：哪一类数据没交出、改看什么
func (e *WithheldError) Error() string {
	return ErrWithheld.Error() + "：" + toolkit.LabelName(e.Label) + "。" + e.Instead
}

// Unwrap 按 errors.Is(err, ErrWithheld) 判断
func (e *WithheldError) Unwrap() error { return ErrWithheld }

// Retention 留存策略（policy.go 按档与用法给出）
type Retention struct {
	Store   bool          // false = 只存占位
	Expires time.Duration // >0 = 到期清原文；0 = 随对话
}

// Stored 存下的一条工具结果（对话消息与调查步骤共用这个形状）
type Stored struct {
	Content   string
	Figure    json.RawMessage
	Access    toolkit.Access // 存时命中的权限与档（读回按它核对当前权限）
	Label     string
	Withheld  *Withheld // 存时就没存（sensitivity）或已清（expired）
	CreatedAt time.Time
	// Redactions 出口兜底换掉的计数、Narrowed 按名单去掉了什么（原文清掉之后照留）
	Redactions []scrub.Count
	Narrowed   command.Narrowing
}

// AuditSink 写一条审计（database.AuditRepository 满足）
type AuditSink interface {
	Create(ctx context.Context, entry *database.AuditLog) error
}

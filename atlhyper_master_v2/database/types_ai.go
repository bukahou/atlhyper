// types_ai.go AI 的对话、消息、服务商、模型、用量上限与报告。

package database

import "time"

// AIConversation AI 对话
type AIConversation struct {
	ID           int64
	UserID       int64
	ClusterID    string
	Title        string
	MessageCount int
	// 累计统计
	TotalInputTokens  int64 // 累计输入 Token
	TotalOutputTokens int64 // 累计输出 Token
	TotalToolCalls    int   // 累计指令数
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// AIConversationUsage 一次提问给对话的累计值加多少
type AIConversationUsage struct {
	InputTokens  int64
	OutputTokens int64
	ToolCalls    int
}

// AIMessage AI 消息
type AIMessage struct {
	ID             int64
	ConversationID int64
	Role           string // user / assistant / tool
	Content        string
	ToolCalls      string // JSON: [{id, name, params, result}]
	// Refs 最终回答引用的对象与按钮（model.ChatRefs 的 JSON）；其余消息为空串
	Refs string
	// 以下只对 tool 消息有意义：读这条结果要的权限、数据档（S0 / S1 / S2）、用法的稳定键、
	// 没存的原因（sensitivity = 凭据档只存占位，expired = 内容档过了保留期已清；空串 = 原文在）
	ViewPermission string
	Sensitivity    string
	AccessLabel    string
	WithheldReason string
	// Redactions 出口兜底换掉的计数（[{kind,count}] 的 JSON）；Narrowed 来源 AI 的查询按名单去掉了什么（JSON）。空串 = 没有
	Redactions string
	Narrowed   string
	// EndReason / HistoryIncomplete 只对提问的最终回答有意义：回答为什么停（ai.ChatEnds 的码）、这次提问有别的部分没存上；
	// 其余消息与改版前的回答为空串 / false
	EndReason         string
	HistoryIncomplete bool
	CreatedAt         time.Time
}

// AI 提供商的状态：最近一次调用的结果
const (
	AIProviderStatusUnknown = "unknown" // 建好后还没调用过
	AIProviderStatusActive  = "active"  // 最近一次调用成功
	AIProviderStatusError   = "error"   // 最近一次调用失败
)

// AIProvider 接入的一个模型：用哪把密钥、哪个模型名、负责哪些用途、用了多少
type AIProvider struct {
	ID          int64
	Name        string // 显示名称 (例: "Gemini本番", "OpenAI予備")
	KeyID       int64  // 用哪一把密钥（AIKey）
	Model       string
	Description string // 说明・备注

	// 以下几项取自它用的那把密钥，读出来时一起带上；⛔ 写模型时不看它们，要改去改那把密钥
	Provider string // 厂商：gemini / openai / anthropic / ollama / bedrock
	APIKey   string // 解开之后的；没有或解不开时为空
	BaseURL  string // 自定义 API 地址（Ollama 等自部署服务使用）
	// KeyUnreadable 存着密钥，但现有的加密密钥解不开（见 AIKey.Unreadable）
	KeyUnreadable bool

	// 角色路由
	Roles                 []string // JSON 解码后的角色列表: ["background","chat"]
	ContextWindowOverride int      // 用户覆盖的上下文窗口 (0=使用模型默认值)

	// 使用统计
	TotalRequests int64
	TotalTokens   int64
	TotalCost     float64
	LastUsedAt    *time.Time
	LastError     string
	LastErrorAt   *time.Time

	// 状态：最近一次调用的结果（AIProviderStatus*）
	Status          string
	StatusCheckedAt *time.Time

	// 审计
	CreatedAt time.Time
	CreatedBy int64
	UpdatedAt time.Time
	UpdatedBy int64
	DeletedAt *time.Time // 软删除
}

// AIProviderModel 提供商支持的模型列表
type AIProviderModel struct {
	ID            int64
	Provider      string // gemini / openai / anthropic
	Model         string // 模型ID (例: gemini-2.0-flash)
	DisplayName   string // 表示名 (例: Gemini 2.0 Flash)
	IsDefault     bool   // 是否为该提供商的默认模型
	SortOrder     int    // 显示顺序
	ContextWindow int    // 上下文窗口大小(tokens)，0=无限制
	CreatedAt     time.Time
}

// AIRoleBudget 角色预算配置
type AIRoleBudget struct {
	Role string

	// 日限额（0 = 无限制）
	DailyInputTokenLimit  int
	DailyOutputTokenLimit int
	DailyCallLimit        int

	// 日消耗（输入不含读缓存）
	DailyInputTokensUsed  int
	DailyOutputTokensUsed int
	DailyCallsUsed        int
	// DailyCacheReadTokensUsed 读缓存的 token：单独记，不设上限
	DailyCacheReadTokensUsed int
	DailyResetAt             *time.Time

	// 月限额（0 = 无限制）
	MonthlyInputTokenLimit  int
	MonthlyOutputTokenLimit int
	MonthlyCallLimit        int

	// 月消耗（输入不含读缓存）
	MonthlyInputTokensUsed  int
	MonthlyOutputTokensUsed int
	MonthlyCallsUsed        int
	// MonthlyCacheReadTokensUsed 读缓存的 token：单独记，不设上限
	MonthlyCacheReadTokensUsed int
	MonthlyResetAt             *time.Time

	// 配置
	FallbackProviderID *int64 // 降级 Provider（可选）
	// 自动触发的最低严重度: "critical" / "high" / "medium" / "low" / "off"
	AutoTriggerMinSeverity string
	// 触发模式: "auto" / "manual" / "schedule"
	AutoTriggerMode string
	// 定时触发窗口（HH:MM 格式，仅 schedule 模式生效）
	ScheduleStartTime string
	ScheduleEndTime   string

	UpdatedAt time.Time
}

// AIBudgetUsage 角色预算的一次记账（次数 +1）
type AIBudgetUsage struct {
	InputTokens     int // 计入输入上限：新的输入与写缓存，不含读缓存
	OutputTokens    int
	CacheReadTokens int // 读缓存：单独记，不计入任何上限
}

// AIReport AI 分析报告（background/analysis 的持久化产出）
type AIReport struct {
	ID         int64
	IncidentID string // 关联事件 ID（可为空：巡检报告无事件）
	ClusterID  string
	Role       string // "background" / "analysis"
	Trigger    string // "incident_created" / "state_changed" / "manual" / "auto_escalation" / "patrol"

	// 报告内容
	Summary           string
	RootCauseAnalysis string
	Recommendations   string // JSON: []Recommendation
	SimilarIncidents  string // JSON: []SimilarMatch

	// analysis 专属
	InvestigationSteps string // JSON: 调查步骤
	EvidenceChain      string // JSON: 证据链
	// Findings 结构化结论（JSON：根因、证实了 / 排除了 / 还不确定）；Proposals 下一步的改动（JSON 数组）。
	// 模型经 submit_report 交报告时才有，旧报告为空串
	Findings  string
	Proposals string
	// RequestedBy 手动发起的人（自动触发为空）；Note 发起时补充的说明（没有为空）
	RequestedBy string
	Note        string
	// IncidentSeverity / IncidentMembers 调查时事件的严重度与成员数（复发时判断严重度升高、成员变多用）；旧报告为空串 / 0
	IncidentSeverity string
	IncidentMembers  int

	// 生成元数据
	ProviderName string
	Model        string
	InputTokens  int
	OutputTokens int
	DurationMs   int64

	// EvidenceAt 按几点的情况查的（开始取证据的时刻）；改版前的为零（读的时候用 AsOf）
	EvidenceAt time.Time
	// Outdated 存下时事件已不是取证据时的样子（model.ReportOutdated*）：结论照看，不据此作废或建方案；还是那时的样子为空串
	Outdated string

	CreatedAt time.Time
}

// AsOf 这份报告按几点的情况写的；改版前没记的按报告时刻减去用时
func (r *AIReport) AsOf() time.Time {
	if !r.EvidenceAt.IsZero() {
		return r.EvidenceAt
	}
	return r.CreatedAt.Add(-time.Duration(r.DurationMs) * time.Millisecond)
}

// NewerThan 同一起事件的两份报告哪份更新：先比存下的时刻，同一时刻比编号。各处「最近的一份」都按它
// （ListByIncident 的顺序、AIReportDialect 与 ActionPlanDialect 里的 SQL 同一个次序）
func (r *AIReport) NewerThan(o *AIReport) bool {
	if c := r.CreatedAt.Compare(o.CreatedAt); c != 0 {
		return c > 0
	}
	return r.ID > o.ID
}

// LatestReport reports 里最近的一份、角色为 role 且满足 ok 的（ok 为 nil = 不另挑）；没有为 nil
func LatestReport(reports []*AIReport, role string, ok func(*AIReport) bool) *AIReport {
	var latest *AIReport
	for _, r := range reports {
		if r.Role == role && (ok == nil || ok(r)) && (latest == nil || r.NewerThan(latest)) {
			latest = r
		}
	}
	return latest
}

// IncidentMark 事件在某一刻的样子（状态与复发次数）：带条件的写入要求它没变
type IncidentMark struct {
	ID         string
	State      string
	Recurrence int
}

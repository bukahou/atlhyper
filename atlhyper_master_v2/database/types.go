// atlhyper_master_v2/database/types.go
// Database 模型定义
// 包含: 所有数据库模型 struct
package database

import (
	"time"
)

// ==================== 模型定义 ====================

// AuditLog 审计日志
// AuditTarget 审计记录的对象：kind 同记录的 resource（如 secret、deployment、user）；集群级对象没有 namespace
type AuditTarget struct {
	Kind      string `json:"kind"`
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

type AuditLog struct {
	ID           int64
	Timestamp    time.Time
	UserID       int64
	Username     string
	Role         int
	Source       string // web / api / ai
	Action       string
	Resource     string
	Method       string
	Path         string // 请求路径（不含查询串）：被操作的对象常常只出现在路径里
	RequestBody  string
	StatusCode   int
	Success      bool
	ErrorMessage string
	IP           string
	UserAgent    string
	DurationMs   int64
	CommandID    string       // 这次请求下发的指令编号（运维操作）；没有下发指令时为空
	Target       *AuditTarget // 这次操作的对象；记不出来时为 nil
	ClusterID    string       // 改的是哪个集群的设置（按集群的设置才有）；全局设置与其它操作为空
	// PlanGapsJSON 批准方案（人批准、或 AtlHyper 自动执行 / 没自动执行）那一刻缺的几项（[]model.PlanNeedGap 的 JSON；"[]" = 都齐）；
	// 别的操作与改版前的记录为空串
	PlanGapsJSON string
	// CommandStatus 下发的指令在指令历史里的状态（pending / running / success / failed / timeout）：
	// 查询时连指令历史取，不存进审计（审计记录写下后不改）；没有指令或历史里没有时为空
	CommandStatus string
}

// AuditQueryOpts 审计查询选项
type AuditQueryOpts struct {
	// Resources 只看这些资源类型（空 = 不限）
	Resources []string
	// ClusterID 只看改这个集群的；AlsoGlobal 里的资源不分集群（集群为空），也算上
	ClusterID  string
	AlsoGlobal []string
	// TargetName 只看这个对象（审计对象的名字）
	TargetName string
	UserID     int64
	Source     string
	Action     string
	Kind       string // 按动作的种类筛选：AuditKindOperation / AuditKindRead；空 = 不筛
	Success    *bool  // nil = 不筛
	Since      time.Time
	Until      time.Time
	Limit      int
	Offset     int
}

// 审计动作的种类（审计页的「只看操作」等筛选）
const (
	AuditKindOperation = "operation" // 改动了东西：新建、修改、删除、执行、吊销
	AuditKindRead      = "read"      // 读取敏感内容：Secret、ConfigMap、容器日志、AI 报告
)

// AuditActionsByKind 每个种类包含哪些动作；动作名与路由表登记的一致
var AuditActionsByKind = map[string][]string{
	AuditKindOperation: {"create", "update", "delete", "execute", "revoke"},
	AuditKindRead:      {"read"},
}

// 审计的资源类型里属于「设置」的几种（路由登记与变更时间线共用这一份）
const (
	AuditResourceProbeTarget    = "probe_target"    // 探测配置（按集群）
	AuditResourceEntryComponent = "entry_component" // 入口路径上声明的共用组件（按集群）
	AuditResourceSLOTarget      = "slo_target"      // SLO 目标（按集群）
	AuditResourceAlertCondition = "alert_condition" // 告警条件（按集群）
	AuditResourceDetector       = "notify_detector" // 自带检测的开关（不分集群）
	AuditResourceAIAutonomy     = "ai_autonomy"     // AI 能做到哪一步（不分集群）
	// AuditResourceAIWritingLanguage 后台调查与复盘的写作语言（不分集群）
	AuditResourceAIWritingLanguage = "ai_writing_language"
	// AuditResourceCodeRegistration 代码来源的人工登记（不分集群；旧的按仓库登记记作 github_repo_services，审计里照留）
	AuditResourceCodeRegistration = "code_registration"
	// AuditResourceCodeSnippet / AuditResourceCodeCommit 读了私有仓库的代码片段 / 一个提交的改动（目标：仓库与「提交:路径#行」或提交号；⛔ 不记代码）
	AuditResourceCodeSnippet = "code_snippet"
	AuditResourceCodeCommit  = "code_commit"
)

// 账号种类（users.kind）
const (
	UserKindHuman   = "human"   // 人：密码或外部身份登录
	UserKindService = "service" // 服务账号：不能登录，只凭访问令牌调用
)

// 账号状态（users.status）
const (
	UserStatusDisabled = 0
	UserStatusActive   = 1
)

// ServiceAccountPasswordHash 服务账号的 password_hash 占位：不是合法的 bcrypt 哈希，任何口令都比对不上
const ServiceAccountPasswordHash = "!service-account-has-no-password"

// User 用户（人与服务账号共用一张表，Kind 区分）
type User struct {
	ID           int64
	Username     string // 服务账号的账号名也在这里，与人的用户名不能重复
	PasswordHash string
	DisplayName  string
	Email        string
	Role         int // 0=Member（与访客同权）, 1=Viewer, 2=Operator, 3=Admin（数值越大权限越高）
	Status       int // 1=Active, 0=Disabled
	Kind         string
	CreatedAt    time.Time
	UpdatedAt    time.Time
	LastLoginAt  *time.Time
	LastLoginIP  string
}

// IsServiceAccount 是否服务账号（种类为空按人处理：建号时不写种类的都是人）
func (u *User) IsServiceAccount() bool {
	return u.Kind == UserKindService
}

// APIToken 访问令牌（服务账号用）。库里只有哈希与显示用前缀，明文只在签发时返回一次
type APIToken struct {
	ID          int64
	UserID      int64
	Name        string
	TokenHash   string
	TokenPrefix string
	ExpiresAt   *time.Time // nil = 不过期
	LastUsedAt  *time.Time // nil = 从未使用
	CreatedBy   string     // 签发人的用户名
	CreatedAt   time.Time
	RevokedAt   *time.Time // nil = 未吊销
}

// IsRevoked 是否已吊销
func (t *APIToken) IsRevoked() bool {
	return t.RevokedAt != nil
}

// IsExpired 在 now 这一刻是否已过期（到期的那一刻起即失效）。
// 令牌校验与列表里的状态都按这一条判断
func (t *APIToken) IsExpired(now time.Time) bool {
	return t.ExpiresAt != nil && !now.Before(*t.ExpiresAt)
}

// ClusterEvent 集群事件（只存 Warning）
// DedupKey = MD5(ClusterID + InvolvedKind + InvolvedNamespace + InvolvedName + Reason)
type ClusterEvent struct {
	ID                int64
	DedupKey          string // 业务去重键
	ClusterID         string
	Namespace         string
	Name              string
	Type              string // Warning（只存 Warning）
	Reason            string
	Message           string
	SourceComponent   string
	SourceHost        string
	InvolvedKind      string
	InvolvedName      string
	InvolvedNamespace string
	FirstTimestamp    time.Time
	LastTimestamp     time.Time
	Count             int32
	CreatedAt         time.Time
	UpdatedAt         time.Time
}

// EventQueryOpts 查询选项
type EventQueryOpts struct {
	Type   string    // 过滤类型: Normal / Warning
	Reason string    // 过滤原因
	Since  time.Time // 起始时间
	Until  time.Time // 结束时间
	Limit  int       // 限制条数
	Offset int       // 偏移量
}

// HourlyEventCount 每小时事件统计
type HourlyEventCount struct {
	Hour         string // 格式: 2006-01-02T15
	WarningCount int
	NormalCount  int
}

// HourlyKindCount 每小时按资源类型统计
type HourlyKindCount struct {
	Hour  string // 格式: 2006-01-02T15
	Kind  string // 资源类型: Pod, Node, Deployment 等
	Count int
}

// Cluster 集群注册表的一行：管理员登记的集群，以及它的 Agent 令牌（只存哈希）
type Cluster struct {
	ClusterID     string // 集群 ID，与 Agent 上报的一致
	Name          string // 显示名称
	Description   string
	TokenHash     string     // 令牌哈希；空串表示尚未签发
	TokenPrefix   string     // 令牌明文的前几个字符，供界面辨认
	TokenIssuedAt *time.Time // 最近一次签发时间
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// CommandHistory 指令历史
type CommandHistory struct {
	ID        int64
	CommandID string // 指令唯一 ID
	ClusterID string
	Source    string // web / ai / mcp
	UserID    int64
	// Issuer 下发者（随指令给 Agent 的同一串，见 toolbase 的下发者格式）；早于这一列的行为空串
	Issuer          string
	Action          string // scale / restart / delete_pod
	TargetKind      string
	TargetNamespace string
	TargetName      string
	Params          string // JSON
	Status          string // command.Status*：pending 等 Agent 来取 / running 已取走 / success / failed / timeout 没取走 / revoked 已撤回 / unknown 结果未知
	Result          string // JSON
	ErrorMessage    string
	CreatedAt       time.Time
	StartedAt       *time.Time
	FinishedAt      *time.Time
	DurationMs      int64
	// ConflictResult 与已存下的结果相反的另一份回执（结论的 JSON，同 Result）：两条都留，Status 以先存下的为准；没有为空串
	ConflictResult string
	ConflictAt     *time.Time
}

// ResultRecord 要记进指令历史的一份执行结果
type ResultRecord struct {
	CommandID string
	// Reporter 回报方的集群；非空而历史属于另一个集群时不记（空串 = 不核对）
	Reporter string
	// Status 落成哪种状态（command.Status* 的 success / failed / unknown）
	Status string
	// ResultJSON 结论（不含输出）；ErrorMessage 执行方的原始错误
	ResultJSON, ErrorMessage string
	At                       time.Time
	// Note 方案下发的指令：方案已有结论时要不要补记（nil = 不补）
	Note PlanReceiptRule
}

// ResultOutcome 记结果的结果（CommandHistoryRepository.RecordResult）
type ResultOutcome int

const (
	ResultNoRecord  ResultOutcome = iota // 没有这条历史（不留痕的查询，或过了保留期已清）
	ResultNotOwned                       // 指令属于另一个集群，没记
	ResultStored                         // 记下了
	ResultDuplicate                      // 已有同样的结论，什么都没改
	ResultConflict                       // 已有相反的结论：原来的不动，这一份另外留下
)

// CommandClaim 交给 Agent 之前占这条指令的结果（CommandHistoryRepository.Claim）
type CommandClaim int

const (
	// CommandClaimed 占到了：历史已记执行中，可以交出去
	CommandClaimed CommandClaim = iota
	// CommandClaimLost 历史在、但已不是等待中（被撤回、判了超时，或已交出去过）：⛔ 不能交
	CommandClaimLost
	// CommandClaimNoRecord 没有这条历史（不留痕的查询）
	CommandClaimNoRecord
)

// CommandQueryOpts 命令查询选项
type CommandQueryOpts struct {
	ClusterID string   // 集群 ID
	Source    string   // web / ai
	Status    string   // pending / running / success / failed / timeout
	Action    string   // restart / scale / delete_pod / cordon / uncordon
	Search    string   // 模糊搜索目标名称
	Actions   []string // 动作属于其中之一（空 = 不限）
	// 目标对象精确匹配（空 = 不限）；类型不分大小写
	TargetKind      string
	TargetNamespace string
	TargetName      string
	Since           time.Time // 创建时间不早于（零值 = 不限）
	Until           time.Time // 创建时间早于（零值 = 不限）
	Limit           int
	Offset          int
}

// Setting 系统设置
type Setting struct {
	Key         string
	Value       string // JSON
	Description string
	UpdatedAt   time.Time
	UpdatedBy   int64
}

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

// AIProvider AI 提供商配置
// AI 提供商的状态：最近一次调用的结果
const (
	AIProviderStatusUnknown = "unknown" // 建好后还没调用过
	AIProviderStatusActive  = "active"  // 最近一次调用成功
	AIProviderStatusError   = "error"   // 最近一次调用失败
)

type AIProvider struct {
	ID          int64
	Name        string // 显示名称 (例: "Gemini本番", "OpenAI予備")
	Provider    string // gemini / openai / anthropic / ollama
	APIKey      string
	Model       string
	BaseURL     string // 自定义 API 地址（Ollama 等自部署服务使用）
	Description string // 说明・备注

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

// ==================== SLO 模型定义 ====================

// SLOTarget SLO 目标配置
type SLOTarget struct {
	ID           int64
	ClusterID    string
	Host         string
	IngressName  string
	IngressClass string
	Namespace    string
	TLS          bool
	// WindowDays SLO 的滚动窗口天数。一个 SLO = 一个固定窗口 + 一组目标，
	// 与用户在页面上选的查看范围无关（那只影响图表画多长）。
	// 默认 7 —— 对齐 ClickHouse 的 7 天 TTL，再长的窗口没有数据支撑。
	WindowDays         int
	AvailabilityTarget float64
	P95LatencyTarget   int
	CreatedAt          time.Time
	UpdatedAt          time.Time
}

// SLORouteMapping IngressRoute 到域名/路径的映射
// Agent 采集 Traefik IngressRoute CRD 后上报，用于将 service 维度的指标转换为 domain/path 维度
type SLORouteMapping struct {
	ID          int64
	ClusterID   string
	Domain      string
	PathPrefix  string
	IngressName string
	Namespace   string
	TLS         bool
	ServiceKey  string // Traefik service 标识，如 namespace-service-port@kubernetes
	ServiceName string
	ServicePort int
	CreatedAt   time.Time
	UpdatedAt   time.Time
}

// ==================== AIOps 模型定义 ====================

// AIOpsBaselineState 基线状态数据库模型
type AIOpsBaselineState struct {
	ClusterID  string
	EntityKey  string
	MetricName string
	EMA        float64
	Variance   float64
	Count      int64
	UpdatedAt  int64
}

// ==================== AIOps Incident 模型定义 ====================

// AIOpsIncident 事件数据库模型
type AIOpsIncident struct {
	ID          string
	ClusterID   string
	State       string
	Severity    string // 峰值严重度：只升不降，关闭后保留
	Subject     string // 主体键：工作负载，或实体自身
	RootCause   string // 领头实体
	PeakRisk    float64
	StartedAt   time.Time
	EscalatedAt *time.Time // 首次升级到「事件中」的时刻；从未升级为 nil
	ResolvedAt  *time.Time
	CloseReason string // "" 未关闭 / "recovered" 观察期满 / "stale" 失联
	DurationS   int64
	Recurrence  int
	Summary     string
	CreatedAt   time.Time
	Source      string // IncidentSourceDetected / IncidentSourceCondition / IncidentSourceDetector
	ConditionID string // Source = condition 时：开立它的告警条件
	// DetectorKey / DetectorTarget Source = detector 时：开立它的那项自带检测与域名
	DetectorKey    string
	DetectorTarget string
	// PreviousIncidentID 恢复后稳定够久又出问题时另开的这一起接在哪一起后面；没有为空串（后一起按这一列反查）
	PreviousIncidentID string
	// CoGroupID 同一时刻一起出问题的那一组（= 代表那一起的事件号，代表自己也记）；不在组里为空串
	CoGroupID string
	// CoGroupRule 状态机开的事件按副本归组的规则（开立时按快照算出；重启后放回时照它判断）；检测开的、认不出的为空串
	CoGroupRule string
	// ExpectedKind 计划内的中断从哪来（aiops.ExpectedKind*）；空串 = 不是计划内的。ExpectedRef 是来源自己认的编号，ExpectedLabel 给人看
	ExpectedKind  string
	ExpectedRef   string
	ExpectedLabel string
	// ExpectedUntil 到这一刻还没恢复就转成正常故障；ExpectedOverdueAt 转的时刻（nil = 没转过，仍按计划内）
	ExpectedUntil     *time.Time
	ExpectedOverdueAt *time.Time
}

// IsExpected 现在按计划内的中断算：标了计划内、还没转成正常故障（与 repo 里 SQL 的 isExpected 同一个判断）
func (inc *AIOpsIncident) IsExpected() bool {
	return inc.ExpectedKind != "" && inc.ExpectedOverdueAt == nil
}

// 事件的来源
const (
	IncidentSourceDetected  = "detected"  // 系统自己发现（风险状态机）
	IncidentSourceCondition = "condition" // 用户定的告警条件过线
	IncidentSourceDetector  = "detector"  // 自带检测（从外面打不开、证书快到期）过线
)

// AIOpsIncidentEntity 受影响实体数据库模型
type AIOpsIncidentEntity struct {
	IncidentID string
	EntityKey  string
	EntityType string
	RLocal     float64
	RFinal     float64
	Role       string
}

// AIOpsIncidentTimeline 事件时间线数据库模型
type AIOpsIncidentTimeline struct {
	ID         int64
	IncidentID string
	Timestamp  time.Time
	EventType  string
	EntityKey  string
	Detail     string
	// ModelDetail 同一条记录交给模型的原文（检测记录的原因码按模型的写法）；没有单独写法与旧记录为空，读的一方退回 Detail
	ModelDetail string
}

// DetailForModel 交给模型的原文：有单独的写法用它，否则就是 Detail
func (t *AIOpsIncidentTimeline) DetailForModel() string {
	if t.ModelDetail != "" {
		return t.ModelDetail
	}
	return t.Detail
}

// AIOpsIncidentSignal 事件里某个成员的某个指标的累计异常记录（关键证据的来源）。
// 每次写「异常检测」时间线时按（事件, 成员, 指标）累计
type AIOpsIncidentSignal struct {
	IncidentID string
	EntityKey  string
	Metric     string
	FirstSeen  time.Time
	LastSeen   time.Time
	Hits       int
	MaxScore   float64
	Detail     string // 最近一次的原文
	Reason     string // 最近一次的原因码（提取器单独给的；旧记录与没有原因码的信号为空）
	// ModelDetail 最近一次交给模型的原文；没有单独写法与旧记录为空，读的一方退回 Detail
	ModelDetail string
}

// AIOpsIncidentLink 拓扑归并：受影响事件归到源头事件。UnlinkedAt 为空表示关联仍有效
type AIOpsIncidentLink struct {
	IncidentID     string
	ClusterID      string
	RootIncidentID string
	Path           string // JSON：依赖路径（aiops.LinkPathStep 数组）
	LinkedAt       time.Time
	UnlinkedAt     *time.Time
}

// AIOpsIncidentImpact 被一起事件连带、自己没开事件的对象（aiops_incident_impacts 一行）
type AIOpsIncidentImpact struct {
	IncidentID string
	ClusterID  string
	EntityKey  string
	Kind       string // service / ingress / external
	Via        string // 经它连带上的那个对象（实体键）
	Edge       string // 那一步的边：calls / routes_to / serves
	Source     string // 证据来源：caller_edge / ingress_slo / probe
	FirstSeen  time.Time
	LastSeen   time.Time
	// FailedCalls 各轮里最大的失败次数（调用、入口为窗口内的失败次数，域名为连续失败次数）
	FailedCalls int64
	// PeakErrorPct 各轮里最高的错误率（百分数）；域名没有错误率为 nil
	PeakErrorPct *float64
}

// AIOpsIncidentK8sEvent 一起事件进行期间记下的、成员的一条 K8s 事件（aiops_incident_k8s_events 一行）。
// FirstAt / LastAt / Count 是 K8s 事件自己记的（同一条在连续几轮快照里都在时不累加）
type AIOpsIncidentK8sEvent struct {
	IncidentID   string
	InvolvedKind string // Pod / Node / Deployment / ReplicaSet …（K8s 原样）
	Namespace    string // 集群级对象为空串
	Name         string
	Type         string // Normal / Warning
	Reason       string
	Message      string // 截到 1 KB
	MessageHash  string // 截断前文字的消息类别（cluster.EventMessageClass，去重键的一部分）；改用类别之前写的行是全文的哈希
	FirstAt      time.Time
	LastAt       time.Time
	Count        int64
}

// AIOpsIncidentRecovery 事件进入恢复观察时记下的服务恢复时刻（aiops_incident_recoveries 一行）
type AIOpsIncidentRecovery struct {
	IncidentID string
	At         time.Time
	Basis      string // pod_ready / pods_ready / probe_ok（aiops.ActualRecovery*）
}

// AIOpsIncidentQueryOpts 事件查询选项
type AIOpsIncidentQueryOpts struct {
	ClusterID string
	State     string
	Severity  string
	// From / To 按开始时间切，左闭右开 [From, To)；零值不限
	From   time.Time
	To     time.Time
	Limit  int
	Offset int
	// ExcludeLinked 不列出归到过源头下的受影响事件（拓扑归并的折叠视图；解除了的也算），
	// 也不列出同一时刻一起出问题那一组里代表以外的几起（折叠到代表下面）
	ExcludeLinked bool
	// Phase active = state 为 warning / incident；resolved = recovery / stable；空 = 不限
	Phase string
	// Unowned 进行中且 incident_owners 里没有；不含计划内的中断
	Unowned bool
	// Open 没关闭的（警告 / 事件中 / 恢复观察中，且没有结束时间）：启动时把还在进行的事件放回内存用
	Open bool
	// PostmortemPending 已恢复，且复盘记录的状态在 PostmortemPendingStatuses 里，或没有记录且严重度在 PostmortemRequiredSeverities 里
	PostmortemPending            bool
	PostmortemPendingStatuses    []string
	PostmortemRequiredSeverities []string
	// Expected 计划内的中断：exclude 不列、only 只列；空 = 都列。转成正常故障的不算计划内
	Expected string
	// ExcludeSubjectNamespaces 主体（命名空间/类型/名字）的命名空间在其中的不算（区分大小写，与 aiops.SplitEntityKey 取的命名空间一致）
	ExcludeSubjectNamespaces []string
}

// AIOpsIncidentQueryOpts.Expected 的取值
const (
	ExpectedExclude = "exclude"
	ExpectedOnly    = "only"
)

// AIOpsIncidentStatsRaw Repository 层返回的统计原始数据
type AIOpsIncidentStatsRaw struct {
	TotalIncidents  int
	ActiveIncidents int
	MTTR            float64
	RecurringCount  int
	BySeverity      map[string]int
	ByState         map[string]int
}

// AIOpsRootCauseCount 根因统计
type AIOpsRootCauseCount struct {
	EntityKey string
	Count     int
}

// ==================== GitHub Integration 模型定义 ====================

// GitHubInstallation GitHub App 安装记录
type GitHubInstallation struct {
	ID             int64     `json:"id"`
	InstallationID int64     `json:"installationId"`
	AccountLogin   string    `json:"accountLogin"`
	CreatedAt      time.Time `json:"createdAt"`
}

// RepoConfig 仓库映射配置
type RepoConfig struct {
	ID             int64     `json:"id"`
	Repo           string    `json:"repo"`
	MappingEnabled bool      `json:"mappingEnabled"`
	CreatedAt      time.Time `json:"createdAt"`
	UpdatedAt      time.Time `json:"updatedAt"`
}

// atlhyper_master_v2/database/interfaces.go
// Database 统一接口定义
// 包含: DB 结构体 + Repository 接口 + Dialect 接口
package database

import (
	"context"
	"database/sql"
	"time"
)

// ==================== DB 结构体 ====================

// DB 数据库统一访问点
// 通过 New() 工厂函数创建，repo.Init() 注入 Repository 实例
type DB struct {
	Audit          AuditRepository
	User           UserRepository
	UserIdentity   UserIdentityRepository
	ServiceAccount ServiceAccountRepository // 服务账号与访问令牌的接口定义见 interfaces_service_account.go
	APIToken       APITokenRepository
	AuthSessions   AuthSessionRepository // 网页登录的会话与刷新令牌，接口定义见 interfaces_auth_session.go
	Event          ClusterEventRepository
	NotifyPolicy   NotifyPolicyRepository // 到 NotifySMTP 为止的接口定义见 interfaces_notify.go
	NotifyAlert    NotifyAlertRepository
	NotifyDelivery NotifyDeliveryRepository
	NotifyReceiver NotifyReceiverRepository
	NotifyRule     NotifyRuleRepository
	NotifySilence  NotifySilenceRepository
	NotifySMTP     NotifySMTPRepository
	NotifyNotice   NotifyNoticeRepository   // 说明类消息（认领、方案的结果），接口定义见 interfaces_notify_notice.go
	NotifyDetector NotifyDetectorRepository // 系统自带检测的开关，接口定义见 interfaces_notify_detector.go
	// MaintenanceWindows 维护时段（接口定义见 interfaces_maintenance_window.go）
	MaintenanceWindows MaintenanceWindowRepository
	Profile            ProfileRepository           // 按需剖析的结果，接口定义见 interfaces_profile.go
	CapacityResult     CapacityResultRepository    // 容量的计算结果，接口定义见 interfaces_capacity.go
	ConformanceReport  ConformanceReportRepository // 接入体检的结果，接口定义见 interfaces_conformance.go
	ErrorGroups        ErrorGroupRepository        // 错误合并的种类与每一回，接口定义见 interfaces_error_group.go
	ProbeTarget        ProbeTargetRepository       // 外部探测的配置，接口定义见 interfaces_probe_target.go
	// EntryComponents 入口路径上的共用组件（按集群的清单，接口定义见 interfaces_entry_component.go）
	EntryComponents EntryComponentRepository
	Cluster         ClusterRepository
	Command         CommandHistoryRepository
	Settings        SettingsRepository
	AIConversation  AIConversationRepository
	AIMessage       AIMessageRepository
	AIProvider      AIProviderRepository
	AIModel         AIProviderModelRepository
	SLO             SLORepository

	AIOpsBaseline AIOpsBaselineRepository
	AIOpsGraph    AIOpsGraphRepository
	AIOpsIncident AIOpsIncidentRepository
	// AIOpsRiskHistory 集群风险分的历史（接口定义见 interfaces_risk_history.go）
	AIOpsRiskHistory AIOpsRiskHistoryRepository
	// ActionPlans 方案（接口定义见 interfaces_action_plan.go）
	ActionPlans ActionPlanRepository
	// IncidentOwners 事件的处理人（接口定义见 interfaces_incident_owner.go）
	IncidentOwners IncidentOwnerRepository
	// AIAutonomy AtlHyper 能做到哪一步（接口定义见 interfaces_ai_autonomy.go）
	AIAutonomy AIAutonomyRepository
	// AlertConditions 告警条件（接口定义见 interfaces_alert_condition.go）
	AlertConditions AlertConditionRepository
	// Postmortems 复盘（接口定义见 interfaces_postmortem.go）
	Postmortems IncidentPostmortemRepository
	// TracedServiceWorkloads 链路服务名与 Deployment 的对应（接口定义见 interfaces_traced_service_workload.go）
	TracedServiceWorkloads TracedServiceWorkloadRepository

	AIRoleBudget AIRoleBudgetRepository
	AIReport     AIReportRepository

	GitHubInstall GitHubInstallationRepository
	RepoConfig    RepoConfigRepository
	// CodeRegistrations 代码来源的人工登记；CodeLocate 镜像标注的缓存与工作负载的版本历史（接口定义见 interfaces_code_locate.go）
	CodeRegistrations CodeRegistrationRepository
	CodeLocate        CodeLocateRepository
	ChangeEvents      ChangeEventRepository // 接口定义见 interfaces_change.go
	// NodeBoots 节点上次见到的开机编号与内核版本（接口定义见 interfaces_node_boot.go）
	NodeBoots NodeBootRepository
	// AIToolStats 「AI 应用」页按工具那一栏从库里数的（接口定义见 interfaces_ai_tool_stats.go）
	AIToolStats AIToolStatsRepository

	Conn *sql.DB // 导出供 repo 包使用

	// SchemaVersion 启动时迁移完成后的表结构版本（关于页显示）
	SchemaVersion int64
}

// Close 关闭数据库连接
func (db *DB) Close() error {
	return db.Conn.Close()
}

// ==================== Repository 接口 ====================

// AuditRepository 审计日志接口
type AuditRepository interface {
	Create(ctx context.Context, log *AuditLog) error
	List(ctx context.Context, opts AuditQueryOpts) ([]*AuditLog, error)
	Count(ctx context.Context, opts AuditQueryOpts) (int64, error)
	// DeleteBefore 删除早于 before 的审计记录，返回删除的行数
	DeleteBefore(ctx context.Context, before time.Time) (int64, error)
}

// UserRepository 用户接口。
//
// users 表里人与服务账号共用（kind 区分）：按 id、按用户名读单个账号不分种类；
// 建号、修改、删除、列表、密码登录只作用于人（服务账号另见 ServiceAccountRepository）。
type UserRepository interface {
	// Create 建一个人的账号（种类一律为 human，调用方给的不作数），成功后回填 ID
	Create(ctx context.Context, user *User) error
	// Update 只改人的账号；id 是服务账号时什么也不改
	Update(ctx context.Context, user *User) error
	// Delete 只删人的账号；id 是服务账号时什么也不删
	Delete(ctx context.Context, id int64) error
	// GetByID 任何种类；不存在返回 (nil, nil)
	GetByID(ctx context.Context, id int64) (*User, error)
	// GetByUsername 任何种类（判重名用）；不存在返回 (nil, nil)
	GetByUsername(ctx context.Context, username string) (*User, error)
	// GetByUsernameForPasswordLogin 密码登录专用：外部身份账号与服务账号视为不存在
	GetByUsernameForPasswordLogin(ctx context.Context, username string) (*User, error)
	// ListHumans 人的账号（不含服务账号）
	ListHumans(ctx context.Context) ([]*User, error)
	UpdateLastLogin(ctx context.Context, id int64, ip string) error
}

// UserIdentityRepository 外部身份（OIDC issuer + subject）→ 本地用户
type UserIdentityRepository interface {
	// FindUserID 按身份查本地用户 ID
	FindUserID(ctx context.Context, issuer, subject string) (userID int64, found bool, err error)
	// CreateUserWithIdentity 同一事务内建 users 行与身份行，成功后回填 user.ID。
	// 身份已存在 → ErrIdentityExists；用户名被占 → ErrUsernameTaken；失败整笔回滚。
	CreateUserWithIdentity(ctx context.Context, user *User, issuer, subject string) error
	// ListFederatedUserIDs 拥有外部身份的用户 ID 集合
	ListFederatedUserIDs(ctx context.Context) (map[int64]bool, error)
	// DeleteByUserID 删除用户时一并清掉其身份行（否则同一身份再登录会撞唯一键）
	DeleteByUserID(ctx context.Context, userID int64) error
}

// ClusterEventRepository Event 持久化接口
type ClusterEventRepository interface {
	// 写入
	Upsert(ctx context.Context, event *ClusterEvent) error
	UpsertBatch(ctx context.Context, events []*ClusterEvent) error

	// 查询
	ListByCluster(ctx context.Context, clusterID string, opts EventQueryOpts) ([]*ClusterEvent, error)
	ListByInvolvedResource(ctx context.Context, clusterID, kind, namespace, name string) ([]*ClusterEvent, error)
	ListByType(ctx context.Context, clusterID, eventType string, since time.Time) ([]*ClusterEvent, error)

	// 告警服务专用
	GetLatestEventID(ctx context.Context) (int64, error)
	GetEventsSince(ctx context.Context, sinceID int64) ([]*ClusterEvent, error)

	// 清理
	DeleteBefore(ctx context.Context, clusterID string, before time.Time) (int64, error)
	DeleteOldest(ctx context.Context, clusterID string, keepCount int) (int64, error)

	// 统计
	CountByCluster(ctx context.Context, clusterID string) (int64, error)
	CountByHour(ctx context.Context, clusterID string, hours int) ([]HourlyEventCount, error)
	CountByHourAndKind(ctx context.Context, clusterID string, hours int) ([]HourlyKindCount, error)
}

// ClusterRepository 集群接口
type ClusterRepository interface {
	// Create 登记集群；集群 ID 已存在时返回 ErrClusterExists
	Create(ctx context.Context, cluster *Cluster) error
	// UpdateProfile 修改显示名与描述；集群未登记时返回 ErrClusterNotFound
	UpdateProfile(ctx context.Context, clusterID, name, description string) error
	// SetToken 写入新签发令牌的哈希，旧令牌随之失效；集群未登记时返回 ErrClusterNotFound
	SetToken(ctx context.Context, clusterID, tokenHash, tokenPrefix string, issuedAt time.Time) error
	// Delete 删除登记（令牌随之失效）；集群未登记时返回 ErrClusterNotFound
	Delete(ctx context.Context, clusterID string) error
	// GetByID 未登记时返回 (nil, nil)
	GetByID(ctx context.Context, clusterID string) (*Cluster, error)
	// GetByTokenHash 按令牌哈希查集群；哈希为空或查不到时返回 (nil, nil)
	GetByTokenHash(ctx context.Context, tokenHash string) (*Cluster, error)
	// List 全部已登记的集群，按集群 ID 排序
	List(ctx context.Context) ([]*Cluster, error)
}

// CommandHistoryRepository 指令历史接口
type CommandHistoryRepository interface {
	Create(ctx context.Context, cmd *CommandHistory) error
	// UpdateFrom 当前状态在 from 里时写入 cmd 的状态与结果；状态已被别处改过（影响 0 行）时返回 false、什么都不写。
	// 没有「不看状态就改」的写法：清理、撤回、超时与回执会同时来改同一行
	UpdateFrom(ctx context.Context, cmd *CommandHistory, from ...string) (bool, error)
	// RecordResult 把一份执行结果记进历史：还没有结论的写上，已有同样结论的不动，相反的另外留下（两条都在，以先存下的为准）。
	// 方案下发的指令，按 r.Note 在同一个事务里核对要不要补记进方案与事件时间线；同样的结论再来不再核对（同一条只补一次）
	RecordResult(ctx context.Context, r ResultRecord) (ResultOutcome, error)
	// Claim 交给 Agent 之前把这条指令从等待中记为执行中（at 是取走的时刻）。与撤回竞争同一行，只有一个会成
	Claim(ctx context.Context, cmdID string, at time.Time) (CommandClaim, error)
	// Revoke 还没被取走的指令记为已撤回；已经不是等待中时返回 false、什么都不写
	Revoke(ctx context.Context, cmdID, reason string, at time.Time) (bool, error)
	GetByCommandID(ctx context.Context, cmdID string) (*CommandHistory, error)
	ListByCluster(ctx context.Context, clusterID string, limit, offset int) ([]*CommandHistory, error)
	// 新增：带筛选条件的列表查询
	List(ctx context.Context, opts CommandQueryOpts) ([]*CommandHistory, error)
	Count(ctx context.Context, opts CommandQueryOpts) (int64, error)
	// DeleteBefore 删除创建时间早于 before 的历史，返回删除的行数。状态在 keepPlanStatuses 里的方案下发过的指令不删
	DeleteBefore(ctx context.Context, before time.Time, keepPlanStatuses []string) (int64, error)
}

// SettingsRepository 设置接口
type SettingsRepository interface {
	Get(ctx context.Context, key string) (*Setting, error)
	GetByPrefix(ctx context.Context, prefix string) ([]*Setting, error)
	Set(ctx context.Context, setting *Setting) error
	Delete(ctx context.Context, key string) error
	List(ctx context.Context) ([]*Setting, error)
}

// AIConversationRepository AI 对话接口
type AIConversationRepository interface {
	Create(ctx context.Context, conv *AIConversation) error
	// RecordActivity 对话有了新的回答：累计值在库里相加（同一对话可以同时有几次提问），消息数按库里实有的算，
	// 最后提问时刻记为 at。对话已被删掉时什么也不做
	RecordActivity(ctx context.Context, id int64, usage AIConversationUsage, at time.Time) error
	Delete(ctx context.Context, id int64) error
	GetByID(ctx context.Context, id int64) (*AIConversation, error)
	ListByUser(ctx context.Context, userID int64, limit, offset int) ([]*AIConversation, error)
	// DeleteInactiveBefore 最后一次提问（updated_at）早于 before 的对话连同消息一起删，返回删了几个对话
	DeleteInactiveBefore(ctx context.Context, before time.Time) (int64, error)
}

// AIMessageRepository AI 消息接口
type AIMessageRepository interface {
	Create(ctx context.Context, msg *AIMessage) error
	ListByConversation(ctx context.Context, convID int64) ([]*AIMessage, error)
	DeleteByConversation(ctx context.Context, convID int64) error
	// ClearToolContentBefore 早于 before 的内容档工具结果清原文（行保留），返回清了几行
	ClearToolContentBefore(ctx context.Context, before time.Time) (int64, error)
}

// AIProviderRepository AI 提供商配置接口
type AIProviderRepository interface {
	Create(ctx context.Context, p *AIProvider) error
	Update(ctx context.Context, p *AIProvider) error
	Delete(ctx context.Context, id int64) error // 软删除，同时清空 API Key（没有恢复已删除的入口，再用要重新添加）
	GetByID(ctx context.Context, id int64) (*AIProvider, error)
	List(ctx context.Context) ([]*AIProvider, error) // deleted_at IS NULL

	// 角色路由
	UpdateRoles(ctx context.Context, id int64, roles []string) error
	FindByRole(ctx context.Context, role string) (*AIProvider, error)

	// 统计更新
	IncrementUsage(ctx context.Context, id int64, requests, tokens int64, cost float64) error
	UpdateStatus(ctx context.Context, id int64, status, errorMsg string) error
}

// AIProviderModelRepository 提供商模型管理接口
type AIProviderModelRepository interface {
	Create(ctx context.Context, m *AIProviderModel) error
	Delete(ctx context.Context, id int64) error
	GetByID(ctx context.Context, id int64) (*AIProviderModel, error)
	ListByProvider(ctx context.Context, provider string) ([]*AIProviderModel, error)
	ListAll(ctx context.Context) ([]*AIProviderModel, error)
	GetDefaultModel(ctx context.Context, provider string) (*AIProviderModel, error)
}

// SLORepository SLO 配置与路由映射访问接口
// 时序数据（raw/hourly）已迁移至 OTelSnapshot + ClickHouse
type SLORepository interface {
	// Targets
	GetTargets(ctx context.Context, clusterID string) ([]*SLOTarget, error)
	GetTargetsByHost(ctx context.Context, clusterID, host string) ([]*SLOTarget, error)
	UpsertTarget(ctx context.Context, t *SLOTarget) error
	DeleteTarget(ctx context.Context, clusterID, host, timeRange string) error

	// Route Mapping
	UpsertRouteMapping(ctx context.Context, m *SLORouteMapping) error
	GetRouteMappingByServiceKey(ctx context.Context, clusterID, serviceKey string) (*SLORouteMapping, error)
	GetRouteMappingsByDomain(ctx context.Context, clusterID, domain string) ([]*SLORouteMapping, error)
	GetAllRouteMappings(ctx context.Context, clusterID string) ([]*SLORouteMapping, error)
	GetAllDomains(ctx context.Context, clusterID string) ([]string, error)
	// DeleteRouteMapping 删一条（集群 + 域名 + 路径 + 后端，与表的唯一键相同）
	DeleteRouteMapping(ctx context.Context, clusterID, domain, pathPrefix, serviceKey string) error
}

// ==================== AI Role Budget Repository 接口 ====================

// AIRoleBudgetRepository 角色预算接口
type AIRoleBudgetRepository interface {
	Get(ctx context.Context, role string) (*AIRoleBudget, error)
	ListAll(ctx context.Context) ([]*AIRoleBudget, error)
	Upsert(ctx context.Context, budget *AIRoleBudget) error
	Delete(ctx context.Context, role string) error
	IncrementUsage(ctx context.Context, role string, usage AIBudgetUsage) error
	// ResetDailyUsage / ResetMonthlyUsage 只在库里记的上次重置早于 periodStart（或从没重置过）时清零并把重置时间记为 now，
	// 判断与清零是同一条语句；返回这次是否清了（false = 本期已经有人清过，库里的用量是本期的）
	ResetDailyUsage(ctx context.Context, role string, periodStart, now time.Time) (bool, error)
	ResetMonthlyUsage(ctx context.Context, role string, periodStart, now time.Time) (bool, error)
}

// ==================== AI Report Repository 接口 ====================

// AIReportRepository AI 分析报告接口
type AIReportRepository interface {
	Create(ctx context.Context, report *AIReport) error
	// CreateIfIncident 同 Create，另要写入的那一刻事件仍是 mark 的样子（核对与写入是同一条 INSERT）；已经变了时不写、返回 false
	CreateIfIncident(ctx context.Context, report *AIReport, mark IncidentMark) (bool, error)
	// ListByIncident 新的在前（次序见 AIReport.NewerThan）
	ListByIncident(ctx context.Context, incidentID string) ([]*AIReport, error)
	// GetByID 一份报告；没有时 (nil, nil)
	GetByID(ctx context.Context, id int64) (*AIReport, error)
	ListByCluster(ctx context.Context, clusterID, role string, limit int) ([]*AIReport, error)
	CountByClusterAndRole(ctx context.Context, clusterID, role string, since time.Time) (int, error)
	DeleteBefore(ctx context.Context, before time.Time) (int64, error)
	// ClearStepContentBefore 早于 before 的深度分析报告：调查步骤里内容档的结果摘要清空（标「已过保留期」），返回改了几份报告
	ClearStepContentBefore(ctx context.Context, before time.Time) (int64, error)
	UpdateInvestigationSteps(ctx context.Context, id int64, steps string) error
	UpdateResult(ctx context.Context, id int64, report *AIReport) error
	// ReplaceTrigger 第 id 行的触发还是 from 时改成 to；返回改了几行（已不是 from 时为 0）
	ReplaceTrigger(ctx context.Context, id int64, from, to string) (int64, error)
	// ClearOutdated 第 id 行的 Outdated 还是 from 时清空；返回这次是否清了
	ClearOutdated(ctx context.Context, id int64, from string) (bool, error)
}

// ==================== AIOps Repository 接口 ====================

// AIOpsBaselineRepository 基线状态数据访问接口
type AIOpsBaselineRepository interface {
	BatchUpsert(ctx context.Context, states []*AIOpsBaselineState) error
	ListAll(ctx context.Context) ([]*AIOpsBaselineState, error)
	// DeleteEntities 删除某个集群里若干实体的全部基线行（实体已从集群消失）
	DeleteEntities(ctx context.Context, clusterID string, entityKeys []string) error
}

// AIOpsGraphRepository 依赖图快照数据访问接口
type AIOpsGraphRepository interface {
	Save(ctx context.Context, clusterID string, snapshot []byte) error
	Load(ctx context.Context, clusterID string) ([]byte, error)
	ListClusterIDs(ctx context.Context) ([]string, error)
}

// ==================== AIOps Incident Repository 接口 ====================

// AIOpsIncidentRepository 事件数据访问接口
type AIOpsIncidentRepository interface {
	// DeleteResolvedBefore 删除恢复时间早于 before 的事件，返回删除的事件数；未恢复的不删。
	// 有外键的子表随外键级联；没有外键的（处理人、复盘、方案与方案的步骤）在同一个事务里先删
	DeleteResolvedBefore(ctx context.Context, before time.Time) (int64, error)
	CreateIncident(ctx context.Context, inc *AIOpsIncident) error
	GetByID(ctx context.Context, id string) (*AIOpsIncident, error)
	// GetFollowing 接在这一起后面另开的那一起（恢复后稳定够久又出问题）；没有为 nil, nil
	GetFollowing(ctx context.Context, id string) (*AIOpsIncident, error)
	// SetCoGroup 把几起事件记进同一组（同一时刻一起出问题的；groupID = 代表的事件号）
	SetCoGroup(ctx context.Context, groupID string, incidentIDs []string) error
	// SetCoGroupRule 记下一起事件按副本归组的规则（重启后放回时照它判断）
	SetCoGroupRule(ctx context.Context, incidentID, rule string) error
	// ListCoGroup 一组里的各起（含代表），按开立先后；没有这一组为空
	ListCoGroup(ctx context.Context, groupID string) ([]*AIOpsIncident, error)
	// ListForCoGroups 启动时放回归组判断要的事件：since 之后开立的，以及没关闭、在组里的
	ListForCoGroups(ctx context.Context, since time.Time) ([]*AIOpsIncident, error)
	// SetExpected 改一起计划内的中断的来源编号、名字与截止时刻；已转成正常故障的不动
	SetExpected(ctx context.Context, id, ref, label string, until time.Time) error
	// MarkExpectedOverdue 计划内的中断转成正常故障（已转过、不是计划内的不动）
	MarkExpectedOverdue(ctx context.Context, id string, at time.Time) error
	// UpdateState 只改状态；严重度是峰值，由 RaiseSeverity 单独维护
	UpdateState(ctx context.Context, id, state string) error
	// RaiseSeverity 严重度与峰值风险只升不降：传入更低的值不改动
	RaiseSeverity(ctx context.Context, id, severity string, peakRisk float64) error
	// MarkEscalated 记下首次升级到「事件中」的时刻；已有值时不覆盖
	MarkEscalated(ctx context.Context, id string, escalatedAt time.Time) error
	// SetAnomalyDuration 记下异常持续到 endedAt 为止的时长（进入恢复观察期时调用）
	SetAnomalyDuration(ctx context.Context, id string, endedAt time.Time) error
	// Resolve 关闭事件：状态置为 stable，写结束时间与关闭原因；严重度保留。
	// 时长：从恢复观察期关闭的沿用进入观察期时记下的值，其余算到关闭时刻
	Resolve(ctx context.Context, id string, resolvedAt time.Time, reason string) error
	UpdateRootCause(ctx context.Context, id, rootCause string) error
	UpdatePeakRisk(ctx context.Context, id string, peakRisk float64) error
	// RecordRecurrence 复发：复发次数加一、状态改成 state、写入一条复发时间线，同一个事务（要么都成、要么都不成）。
	// 同一起事件在 entry 的时刻已有一条同类时间线时这次复发已经写过：什么都不改，返回 ErrRecurrenceAlreadyRecorded（事件号 + 时刻是幂等键）。
	// 每一步看影响行数：事件不存在或已关闭（不被迟到的复发重开）时 ErrRecurrenceNotApplied，时间线没写上时 ErrRecurrenceTimelineNotWritten，都整笔回滚
	RecordRecurrence(ctx context.Context, id, state string, entry *AIOpsIncidentTimeline) error
	List(ctx context.Context, opts AIOpsIncidentQueryOpts) ([]*AIOpsIncident, error)
	Count(ctx context.Context, opts AIOpsIncidentQueryOpts) (int, error)
	AddEntity(ctx context.Context, entity *AIOpsIncidentEntity) error
	GetEntities(ctx context.Context, incidentID string) ([]*AIOpsIncidentEntity, error)
	AddTimeline(ctx context.Context, entry *AIOpsIncidentTimeline) error
	GetTimeline(ctx context.Context, incidentID string) ([]*AIOpsIncidentTimeline, error)
	// UpsertSignal 累计一条信号记录：首次插入，之后更新最近时刻、次数 +1、最高分取大、原文换成最新
	UpsertSignal(ctx context.Context, signal *AIOpsIncidentSignal) error
	// GetSignals 某个事件的全部信号记录
	GetSignals(ctx context.Context, incidentID string) ([]*AIOpsIncidentSignal, error)
	// SaveLink 写入或更新一条关联（以受影响事件为键，换源头时覆盖；会清掉解除时刻）
	SaveLink(ctx context.Context, link *AIOpsIncidentLink) error
	// UnlinkIncident 解除受影响事件的关联（写解除时刻）；没有有效关联时不报错
	UnlinkIncident(ctx context.Context, incidentID string, at time.Time) error
	// ListActiveLinks 某个集群当前有效的关联；clusterID 为空 = 全部集群
	ListActiveLinks(ctx context.Context, clusterID string) ([]*AIOpsIncidentLink, error)
	// ListEverLinks 某个集群曾经有过的关联（含已解除的）：归并过的事件一直算在源头下（列表、计数、详情）
	ListEverLinks(ctx context.Context, clusterID string) ([]*AIOpsIncidentLink, error)
	// UpsertImpact 记一个被连带的对象：没有就插入；有就最近时刻、失败次数、峰值错误率各取大，首次与经哪条路不变。
	// 这起事件已有 limit 个对象时新的不插入（已有的照常更新），stored 为假
	UpsertImpact(ctx context.Context, impact *AIOpsIncidentImpact, limit int) (stored bool, err error)
	// MarkImpactChecked 记下这起事件进行期间这一类证据取到过（已记过的不变）
	MarkImpactChecked(ctx context.Context, incidentID, source string, at time.Time) error
	// ListImpacts 一起事件的被连带对象（按首次先后）
	ListImpacts(ctx context.Context, incidentID string) ([]*AIOpsIncidentImpact, error)
	// ListImpactChecks 一起事件进行期间取到过的证据类别
	ListImpactChecks(ctx context.Context, incidentID string) ([]string, error)
	// ListActiveImpacts 某个集群里还在进行（警告 / 事件中）的事件的被连带对象
	ListActiveImpacts(ctx context.Context, clusterID string) ([]*AIOpsIncidentImpact, error)
	// UpsertK8sEvent 记一条事件成员的 K8s 事件（按对象、原因、消息类别去重）：没有就插入；有就首次取早、最近与次数取大。
	// 这起事件已有 limit 行时新的不插入（已有的照常更新）
	UpsertK8sEvent(ctx context.Context, event *AIOpsIncidentK8sEvent, limit int) error
	// ListK8sEvents 一起事件记下的 K8s 事件（按最近一次倒序）
	ListK8sEvents(ctx context.Context, incidentID string) ([]*AIOpsIncidentK8sEvent, error)
	// SetRecovery 记下（覆盖）一起事件的服务恢复时刻；DeleteRecovery 删掉（没有时不报错）
	SetRecovery(ctx context.Context, rec *AIOpsIncidentRecovery) error
	DeleteRecovery(ctx context.Context, incidentID string) error
	// GetRecovery 一起事件记下的服务恢复时刻；没记下时 found = false
	GetRecovery(ctx context.Context, incidentID string) (rec *AIOpsIncidentRecovery, found bool, err error)
	GetIncidentStats(ctx context.Context, clusterID string, since time.Time) (*AIOpsIncidentStatsRaw, error)
	TopRootCauses(ctx context.Context, clusterID string, since time.Time, limit int) ([]AIOpsRootCauseCount, error)
	// ListByEntity 某个集群里与指定实体相关的事件：主体是它，或成员实体里有它（键只在集群内唯一）
	// entityKeys 同一个实体的几种写法（服务实体键带环境时加上去掉环境的旧键），任一个对上就算
	ListByEntity(ctx context.Context, clusterID string, entityKeys []string, since time.Time) ([]*AIOpsIncident, error)
}

// ==================== GitHub Integration Repository 接口 ====================

// GitHubInstallationRepository GitHub App 安装记录接口
type GitHubInstallationRepository interface {
	Upsert(ctx context.Context, inst *GitHubInstallation) error
	Get(ctx context.Context) (*GitHubInstallation, error)
	Delete(ctx context.Context) error
}

// RepoConfigRepository 仓库映射配置接口
type RepoConfigRepository interface {
	Upsert(ctx context.Context, config *RepoConfig) error
	GetByRepo(ctx context.Context, repo string) (*RepoConfig, error)
	List(ctx context.Context) ([]*RepoConfig, error)
	Delete(ctx context.Context, repo string) error
}

// ==================== Dialect 接口 ====================

// Dialect 数据库方言接口
// 每种数据库引擎 (SQLite, MySQL, PostgreSQL) 提供自己的实现
// Dialect 负责 SQL 生成和行扫描（各 DB 的类型映射不同）
type Dialect interface {
	Audit() AuditDialect
	User() UserDialect
	UserIdentity() UserIdentityDialect
	ServiceAccount() ServiceAccountDialect
	APIToken() APITokenDialect
	AuthSession() AuthSessionDialect
	Event() EventDialect
	NotifyPolicy() NotifyPolicyDialect
	NotifyAlert() NotifyAlertDialect
	NotifyDelivery() NotifyDeliveryDialect
	NotifyReceiver() NotifyReceiverDialect
	NotifyRule() NotifyRuleDialect
	NotifySilence() NotifySilenceDialect
	NotifySMTP() NotifySMTPDialect
	NotifyNotice() NotifyNoticeDialect
	ProbeTarget() ProbeTargetDialect
	EntryComponent() EntryComponentDialect
	NotifyDetector() NotifyDetectorDialect
	MaintenanceWindow() MaintenanceWindowDialect
	Profile() ProfileDialect
	CapacityResult() CapacityResultDialect
	ConformanceReport() ConformanceReportDialect
	ErrorGroup() ErrorGroupDialect
	Cluster() ClusterDialect
	Command() CommandDialect
	Settings() SettingsDialect
	AIConversation() AIConversationDialect
	AIMessage() AIMessageDialect
	AIProvider() AIProviderDialect
	AIProviderModel() AIProviderModelDialect
	SLO() SLODialect
	AIRoleBudget() AIRoleBudgetDialect
	AIReport() AIReportDialect

	AIOpsBaseline() AIOpsBaselineDialect
	AIOpsGraph() AIOpsGraphDialect
	AIOpsIncident() AIOpsIncidentDialect
	AIOpsRiskHistory() AIOpsRiskHistoryDialect
	ActionPlan() ActionPlanDialect
	IncidentOwner() IncidentOwnerDialect
	AIAutonomy() AIAutonomyDialect
	AlertCondition() AlertConditionDialect
	Postmortem() IncidentPostmortemDialect
	TracedServiceWorkload() TracedServiceWorkloadDialect
	NodeBoot() NodeBootDialect
	AIToolStats() AIToolStatsDialect
	GitHubInstall() GitHubInstallDialect
	RepoConfig() RepoConfigDialect
	CodeRegistration() CodeRegistrationDialect
	CodeLocate() CodeLocateDialect
	ChangeEvent() ChangeEventDialect
	Migrate(db *sql.DB) error
	// SchemaVersion 已执行到的表结构迁移编号
	SchemaVersion(db *sql.DB) (int64, error)
}

// AuditDialect 审计日志 SQL 方言
type AuditDialect interface {
	Insert(log *AuditLog) (query string, args []any)
	List(opts AuditQueryOpts) (query string, args []any)
	Count(opts AuditQueryOpts) (query string, args []any)
	DeleteBefore(before time.Time) (query string, args []any)
	ScanRow(rows *sql.Rows) (*AuditLog, error)
}

// UserDialect 用户 SQL 方言
type UserDialect interface {
	// Insert 写入人的账号（kind = human）
	Insert(user *User) (query string, args []any)
	Update(user *User) (query string, args []any)
	Delete(id int64) (query string, args []any)
	SelectByID(id int64) (query string, args []any)
	SelectByUsername(username string) (query string, args []any)
	SelectByUsernameForPasswordLogin(username string) (query string, args []any)
	SelectHumans() (query string, args []any)
	UpdateLastLogin(id int64, ip string) (query string, args []any)
	ScanRow(rows *sql.Rows) (*User, error)
}

// UserIdentityDialect 外部身份 SQL 方言
type UserIdentityDialect interface {
	Insert(userID int64, issuer, subject string) (query string, args []any)
	SelectUserID(issuer, subject string) (query string, args []any)
	SelectFederatedUserIDs() (query string, args []any)
	DeleteByUserID(userID int64) (query string, args []any)
	// ClassifyInsertError 把约束冲突映射为 ErrIdentityExists / ErrUsernameTaken，其余原样返回
	ClassifyInsertError(err error) error
}

// EventDialect 事件 SQL 方言
type EventDialect interface {
	Upsert(event *ClusterEvent) (query string, args []any)
	ListByCluster(clusterID string, opts EventQueryOpts) (query string, args []any)
	ListByInvolvedResource(clusterID, kind, namespace, name string) (query string, args []any)
	ListByType(clusterID, eventType string, since time.Time) (query string, args []any)
	DeleteBefore(clusterID string, before time.Time) (query string, args []any)
	CountByCluster(clusterID string) (query string, args []any)
	CountByHour(clusterID string, since time.Time) (query string, args []any)
	CountByHourAndKind(clusterID string, since time.Time) (query string, args []any)
	ScanRow(rows *sql.Rows) (*ClusterEvent, error)
	ScanHourlyCount(rows *sql.Rows) (*HourlyEventCount, error)
	ScanHourlyKindCount(rows *sql.Rows) (*HourlyKindCount, error)
}

// ClusterDialect 集群 SQL 方言
type ClusterDialect interface {
	Insert(cluster *Cluster, now time.Time) (query string, args []any)
	UpdateProfile(clusterID, name, description string, now time.Time) (query string, args []any)
	UpdateToken(clusterID, tokenHash, tokenPrefix string, issuedAt, now time.Time) (query string, args []any)
	Delete(clusterID string) (query string, args []any)
	SelectByID(clusterID string) (query string, args []any)
	SelectByTokenHash(tokenHash string) (query string, args []any)
	SelectAll() (query string, args []any)
	ScanRow(rows *sql.Rows) (*Cluster, error)
	// IsDuplicateKey 判断插入失败是否因为集群 ID 已存在
	IsDuplicateKey(err error) bool
}

// CommandDialect 指令历史 SQL 方言
type CommandDialect interface {
	Insert(cmd *CommandHistory) (query string, args []any)
	UpdateFrom(cmd *CommandHistory, from []string) (query string, args []any)
	Claim(cmdID string, at time.Time) (query string, args []any)
	// KeepConflict 留下与已存结果相反的那一份（只留第一份）
	KeepConflict(cmdID, resultJSON string, at time.Time) (query string, args []any)
	// Revoke 还没被取走（等待中）的指令记为已撤回，写明原因
	Revoke(cmdID, reason string, at time.Time) (query string, args []any)
	SelectByCommandID(cmdID string) (query string, args []any)
	SelectByCluster(clusterID string, limit, offset int) (query string, args []any)
	// 新增：带筛选条件的查询
	SelectWithOpts(opts CommandQueryOpts) (query string, args []any)
	CountWithOpts(opts CommandQueryOpts) (query string, args []any)
	DeleteBefore(before time.Time, keepPlanStatuses []string) (query string, args []any)
	ScanRow(rows *sql.Rows) (*CommandHistory, error)
}

// SettingsDialect 设置 SQL 方言
type SettingsDialect interface {
	SelectByKey(key string) (query string, args []any)
	SelectByPrefix(prefix string) (query string, args []any)
	Upsert(s *Setting) (query string, args []any)
	Delete(key string) (query string, args []any)
	SelectAll() (query string, args []any)
	ScanRow(rows *sql.Rows) (*Setting, error)
}

// AIConversationDialect AI 对话 SQL 方言
type AIConversationDialect interface {
	Insert(conv *AIConversation) (query string, args []any)
	RecordActivity(id int64, usage AIConversationUsage, at time.Time) (query string, args []any)
	Delete(id int64) (query string, args []any)
	SelectByID(id int64) (query string, args []any)
	SelectByUser(userID int64, limit, offset int) (query string, args []any)
	ScanRow(rows *sql.Rows) (*AIConversation, error)
	// DeleteInactiveBefore 先删消息、再删对话的两条语句（参数都是 before 的时刻）
	DeleteInactiveBefore() (deleteMessages, deleteConversations string)
}

// AIMessageDialect AI 消息 SQL 方言
type AIMessageDialect interface {
	Insert(msg *AIMessage) (query string, args []any)
	SelectByConversation(convID int64) (query string, args []any)
	DeleteByConversation(convID int64) (query string, args []any)
	ClearToolContentBefore(before time.Time) (query string, args []any)
	ScanRow(rows *sql.Rows) (*AIMessage, error)
}

// AIProviderDialect AI 提供商 SQL 方言
type AIProviderDialect interface {
	Insert(p *AIProvider) (query string, args []any)
	Update(p *AIProvider) (query string, args []any)
	// Delete 软删除，同时清空 API Key
	Delete(id int64) (query string, args []any)
	SelectByID(id int64) (query string, args []any)
	SelectAll() (query string, args []any)
	// SelectAllIncludingDeleted 连同软删除的行（换加密密钥后重新加密时整张表都看；软删除的行删除时已清空 API Key，空值不写）
	SelectAllIncludingDeleted() (query string, args []any)
	UpdateRoles(id int64, rolesJSON string) (query string, args []any)
	IncrementUsage(id int64, requests, tokens int64, cost float64) (query string, args []any)
	UpdateStatus(id int64, status, errorMsg string) (query string, args []any)
	// UpdateAPIKey 只改密文（换加密密钥后重新加密用），⛔ 不动其他字段与 updated_at
	UpdateAPIKey(id int64, sealedAPIKey string) (query string, args []any)
	ScanRow(rows *sql.Rows) (*AIProvider, error)
}

// AIProviderModelDialect 提供商模型 SQL 方言
type AIProviderModelDialect interface {
	Insert(m *AIProviderModel) (query string, args []any)
	Delete(id int64) (query string, args []any)
	SelectByID(id int64) (query string, args []any)
	SelectByProvider(provider string) (query string, args []any)
	SelectAll() (query string, args []any)
	SelectDefault(provider string) (query string, args []any)
	ScanRow(rows *sql.Rows) (*AIProviderModel, error)
}

// AIRoleBudgetDialect 角色预算 SQL 方言
type AIRoleBudgetDialect interface {
	Upsert(b *AIRoleBudget) (query string, args []any)
	SelectByRole(role string) (query string, args []any)
	SelectAll() (query string, args []any)
	Delete(role string) (query string, args []any)
	IncrementUsage(role string, usage AIBudgetUsage) (query string, args []any)
	ResetDailyUsage(role string, periodStart, now time.Time) (query string, args []any)
	ResetMonthlyUsage(role string, periodStart, now time.Time) (query string, args []any)
	ScanRow(rows *sql.Rows) (*AIRoleBudget, error)
}

// AIReportDialect AI 分析报告 SQL 方言
type AIReportDialect interface {
	Insert(r *AIReport) (query string, args []any)
	InsertIfIncident(r *AIReport, mark IncidentMark) (query string, args []any)
	SelectByIncident(incidentID string) (query string, args []any)
	SelectByID(id int64) (query string, args []any)
	SelectByCluster(clusterID, role string, limit int) (query string, args []any)
	CountByClusterAndRole(clusterID, role string, since time.Time) (query string, args []any)
	DeleteBefore(before time.Time) (query string, args []any)
	ClearStepContentBefore(before time.Time) (query string, args []any)
	UpdateInvestigationSteps(id int64, steps string) (query string, args []any)
	UpdateResult(id int64, r *AIReport) (query string, args []any)
	ReplaceTrigger(id int64, from, to string) (query string, args []any)
	ClearOutdated(id int64, from string) (query string, args []any)
	ScanRow(rows *sql.Rows) (*AIReport, error)
}

// SLODialect SLO 配置与路由映射 SQL 方言
// 时序数据（raw/hourly）已迁移至 OTelSnapshot + ClickHouse
type SLODialect interface {
	// Targets
	SelectTargets(clusterID string) (query string, args []any)
	SelectTargetsByHost(clusterID, host string) (query string, args []any)
	UpsertTarget(t *SLOTarget) (query string, args []any)
	DeleteTarget(clusterID, host, timeRange string) (query string, args []any)
	ScanTarget(rows *sql.Rows) (*SLOTarget, error)

	// Route Mapping
	UpsertRouteMapping(m *SLORouteMapping) (query string, args []any)
	SelectRouteMappingByServiceKey(clusterID, serviceKey string) (query string, args []any)
	SelectRouteMappingsByDomain(clusterID, domain string) (query string, args []any)
	SelectAllRouteMappings(clusterID string) (query string, args []any)
	SelectAllDomains(clusterID string) (query string, args []any)
	DeleteRouteMapping(clusterID, domain, pathPrefix, serviceKey string) (query string, args []any)
	ScanRouteMapping(rows *sql.Rows) (*SLORouteMapping, error)
}

// ==================== AIOps Dialect 接口 ====================

// AIOpsBaselineDialect 基线 SQL 方言
type AIOpsBaselineDialect interface {
	Upsert(state *AIOpsBaselineState) (query string, args []any)
	SelectAll() (query string, args []any)
	DeleteEntity(clusterID, entityKey string) (query string, args []any)
	ScanRow(rows *sql.Rows) (*AIOpsBaselineState, error)
}

// AIOpsGraphDialect 依赖图 SQL 方言
type AIOpsGraphDialect interface {
	Upsert(clusterID string, snapshot []byte) (query string, args []any)
	SelectByCluster(clusterID string) (query string, args []any)
	SelectAllClusterIDs() (query string, args []any)
	ScanSnapshot(rows *sql.Rows) (clusterID string, data []byte, err error)
}

// ==================== AIOps Incident Dialect 接口 ====================

// AIOpsIncidentDialect 事件 SQL 方言
type AIOpsIncidentDialect interface {
	DeleteResolvedBefore(before time.Time) (string, []any)
	// DeleteResolvedChildren 依次执行的几条删除（没有外键的子表），每条只有一个参数：截止时刻
	DeleteResolvedChildren() []string
	InsertIncident(inc *AIOpsIncident) (string, []any)
	SelectByID(id string) (string, []any)
	SelectFollowing(id string) (string, []any)
	SetCoGroup(groupID string, incidentIDs []string) (string, []any)
	SetCoGroupRule(incidentID, rule string) (string, []any)
	SelectCoGroup(groupID string) (string, []any)
	SelectForCoGroups(since time.Time) (string, []any)
	SetExpected(id, ref, label string, until time.Time) (string, []any)
	MarkExpectedOverdue(id string, at time.Time) (string, []any)
	UpdateState(id, state string) (string, []any)
	RaiseSeverity(id, severity string, peakRisk float64) (string, []any)
	MarkEscalated(id string, escalatedAt time.Time) (string, []any)
	SetAnomalyDuration(id string, endedAt time.Time) (string, []any)
	Resolve(id string, resolvedAt time.Time, reason string) (string, []any)
	UpdateRootCause(id, rootCause string) (string, []any)
	UpdatePeakRisk(id string, peakRisk float64) (string, []any)
	// Recur 还没关闭、这一时刻（秒）还没有 eventType 类时间线的事件复发：次数加一、状态改成 state（一条语句）；
	// 不存在、已关闭或这次复发已写过时影响 0 行
	Recur(id, state, eventType string, at time.Time) (string, []any)
	// CountTimelineAt 这起事件在 at 这一时刻（秒）有几条 eventType 类的时间线
	CountTimelineAt(incidentID, eventType string, at time.Time) (string, []any)
	InsertEntity(entity *AIOpsIncidentEntity) (string, []any)
	SelectEntities(incidentID string) (string, []any)
	InsertTimeline(entry *AIOpsIncidentTimeline) (string, []any)
	SelectTimeline(incidentID string) (string, []any)
	UpsertSignal(signal *AIOpsIncidentSignal) (string, []any)
	SelectSignals(incidentID string) (string, []any)
	ScanSignal(rows *sql.Rows) (*AIOpsIncidentSignal, error)
	SaveLink(link *AIOpsIncidentLink) (string, []any)
	UnlinkIncident(incidentID string, at time.Time) (string, []any)
	SelectActiveLinks(clusterID string) (string, []any)
	SelectEverLinks(clusterID string) (string, []any)
	ScanLink(rows *sql.Rows) (*AIOpsIncidentLink, error)
	UpsertImpact(impact *AIOpsIncidentImpact, limit int) (string, []any)
	MarkImpactChecked(incidentID, source string, at time.Time) (string, []any)
	SelectImpacts(incidentID string) (string, []any)
	SelectImpactChecks(incidentID string) (string, []any)
	SelectActiveImpacts(clusterID string) (string, []any)
	ScanImpact(rows *sql.Rows) (*AIOpsIncidentImpact, error)
	UpsertK8sEvent(event *AIOpsIncidentK8sEvent, limit int) (string, []any)
	SelectK8sEvents(incidentID string) (string, []any)
	ScanK8sEvent(rows *sql.Rows) (*AIOpsIncidentK8sEvent, error)
	UpsertRecovery(rec *AIOpsIncidentRecovery) (string, []any)
	DeleteRecovery(incidentID string) (string, []any)
	SelectRecovery(incidentID string) (string, []any)
	// IncidentColumns 事件表的列清单（逗号分隔），顺序与 ScanIncident 一致；prefix 为表别名（如 "i."），可为空
	IncidentColumns(prefix string) string
	ScanIncident(rows *sql.Rows) (*AIOpsIncident, error)
	ScanEntity(rows *sql.Rows) (*AIOpsIncidentEntity, error)
	ScanTimeline(rows *sql.Rows) (*AIOpsIncidentTimeline, error)
}

// ==================== GitHub Integration Dialect 接口 ====================

// GitHubInstallDialect GitHub 安装 SQL 方言
type GitHubInstallDialect interface {
	Upsert(inst *GitHubInstallation) (query string, args []any)
	Select() (query string, args []any)
	Delete() (query string, args []any)
	ScanRow(rows *sql.Rows) (*GitHubInstallation, error)
}

// RepoConfigDialect 仓库配置 SQL 方言
type RepoConfigDialect interface {
	Upsert(config *RepoConfig) (query string, args []any)
	SelectByRepo(repo string) (query string, args []any)
	SelectAll() (query string, args []any)
	Delete(repo string) (query string, args []any)
	ScanRow(rows *sql.Rows) (*RepoConfig, error)
}

// atlhyper_master_v2/database/interfaces.go
// Database 统一接口定义：DB 结构体、方言总表与系统设置；其余各领域的仓库与方言接口在 interfaces_*.go
package database

import (
	"context"
	"database/sql"
)

// ==================== DB 结构体 ====================

// DB 数据库统一访问点
// 通过 New() 工厂函数创建，repo.Init() 注入 Repository 实例
type DB struct {
	Audit          AuditRepository
	User           UserRepository
	UserIdentity   UserIdentityRepository
	SocialAccount  SocialAccountRepository
	Members        MemberRepository // 成员名单，接口定义见 interfaces_member.go
	LocalAccount   LocalAccountRepository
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
	AccountMail    AccountMailRepository    // 给成员寄的信寄成没有，接口定义见 interfaces_account_mail.go
	NotifyNotice   NotifyNoticeRepository   // 说明类消息（认领、方案的结果），接口定义见 interfaces_notify_notice.go
	NotifyDetector NotifyDetectorRepository // 系统自带检测的开关，接口定义见 interfaces_notify_detector.go
	// MaintenanceWindows 维护时段（接口定义见 interfaces_maintenance_window.go）
	MaintenanceWindows MaintenanceWindowRepository
	Profile            ProfileRepository           // 按需剖析的结果，接口定义见 interfaces_profile.go
	CapacityResult     CapacityResultRepository    // 容量的计算结果，接口定义见 interfaces_capacity.go
	ConformanceReport  ConformanceReportRepository // 接入体检的结果，接口定义见 interfaces_conformance.go
	HourStats          HourStatsRepository         // 按整点小时算好的统计，接口定义见 interfaces_hour_stats.go
	DayStats           DayStatsRepository          // 按天的统计，接口定义见 interfaces_day_stats.go
	ErrorGroups        ErrorGroupRepository        // 错误合并的种类与每一回，接口定义见 interfaces_error_group.go
	ProbeTarget        ProbeTargetRepository       // 外部探测的配置，接口定义见 interfaces_probe_target.go
	ClusterWatch       ClusterWatchRepository      // 从什么时候开始看各个集群，接口定义见 interfaces_cluster_watch.go
	ProbeAnswered      ProbeOpenedRepository       // 每个对外域名第一次有回应（哪怕是 4xx、5xx）的时刻
	ProbeOutside       ProbeOutsideRepository      // 有人确认过从外面打得开的对外域名，接口定义见 interfaces_probe_outside.go
	// EnvironmentDismissal 谁对环境体检里的哪几样说过「先不管」，接口定义见 interfaces_environment_dismissal.go
	EnvironmentDismissal EnvironmentDismissalRepository
	ProbeOpened          ProbeOpenedRepository // 每个对外域名第一次打开成功的时刻，接口定义见 interfaces_probe_opened.go
	// EntryComponents 入口路径上的共用组件（按集群的清单，接口定义见 interfaces_entry_component.go）
	EntryComponents EntryComponentRepository
	Cluster         ClusterRepository
	Machine         MachineRepository // 不在 K8s 里的机器，接口定义见 interfaces_machine.go
	MachineItem     MachineItemRepository
	MachineUpdate   MachineUpdateRepository
	Command         CommandHistoryRepository
	Settings        SettingsRepository
	AIConversation  AIConversationRepository
	AIMessage       AIMessageRepository
	AIKey           AIKeyRepository
	AIProvider      AIProviderRepository
	AIModel         AIProviderModelRepository
	SLO             SLORepository

	AIOpsBaseline AIOpsBaselineRepository
	AIOpsGraph    AIOpsGraphRepository
	MemoryTrends  MemoryTrendRepository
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
	// ServiceColors 每个服务在页面上是第几种颜色
	ServiceColors ServiceColorRepository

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
	// WorkloadImages StatefulSet / DaemonSet 上次见到的镜像（接口定义见 interfaces_workload_images.go）
	WorkloadImages WorkloadImagesRepository
	// NewUsuals 「持续变差」里被人认作新的平时的几项（接口定义见 interfaces_new_usual.go）
	NewUsuals NewUsualRepository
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

// SettingsRepository 设置接口
type SettingsRepository interface {
	Get(ctx context.Context, key string) (*Setting, error)
	GetByPrefix(ctx context.Context, prefix string) ([]*Setting, error)
	Set(ctx context.Context, setting *Setting) error
	Delete(ctx context.Context, key string) error
	List(ctx context.Context) ([]*Setting, error)
}

// ==================== Dialect 接口 ====================

// Dialect 数据库方言接口
// 每种数据库引擎 (SQLite, MySQL, PostgreSQL) 提供自己的实现
// Dialect 负责 SQL 生成和行扫描（各 DB 的类型映射不同）
type Dialect interface {
	Audit() AuditDialect
	User() UserDialect
	UserIdentity() UserIdentityDialect
	SocialAccount() SocialAccountDialect
	Member() MemberDialect
	LocalAccount() LocalAccountDialect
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
	AccountMail() AccountMailDialect
	NotifyNotice() NotifyNoticeDialect
	ProbeTarget() ProbeTargetDialect
	ClusterWatch() ClusterWatchDialect
	ProbeOpened() ProbeOpenedDialect
	ProbeAnswered() ProbeOpenedDialect
	ProbeOutside() ProbeOutsideDialect
	EnvironmentDismissal() EnvironmentDismissalDialect
	EntryComponent() EntryComponentDialect
	NotifyDetector() NotifyDetectorDialect
	MaintenanceWindow() MaintenanceWindowDialect
	Profile() ProfileDialect
	CapacityResult() CapacityResultDialect
	ConformanceReport() ConformanceReportDialect
	HourStats() HourStatsDialect
	DayStats() DayStatsDialect
	ErrorGroup() ErrorGroupDialect
	Cluster() ClusterDialect
	Machine() MachineDialect
	MachineItem() MachineItemDialect
	MachineUpdate() MachineUpdateDialect
	Command() CommandDialect
	Settings() SettingsDialect
	AIConversation() AIConversationDialect
	AIMessage() AIMessageDialect
	AIKey() AIKeyDialect
	AIProvider() AIProviderDialect
	AIProviderModel() AIProviderModelDialect
	SLO() SLODialect
	AIRoleBudget() AIRoleBudgetDialect
	AIReport() AIReportDialect

	AIOpsBaseline() AIOpsBaselineDialect
	AIOpsGraph() AIOpsGraphDialect
	MemoryTrend() MemoryTrendDialect
	AIOpsIncident() AIOpsIncidentDialect
	AIOpsRiskHistory() AIOpsRiskHistoryDialect
	ActionPlan() ActionPlanDialect
	IncidentOwner() IncidentOwnerDialect
	AIAutonomy() AIAutonomyDialect
	AlertCondition() AlertConditionDialect
	Postmortem() IncidentPostmortemDialect
	TracedServiceWorkload() TracedServiceWorkloadDialect
	ServiceColor() ServiceColorDialect
	NodeBoot() NodeBootDialect
	NewUsual() NewUsualDialect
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

// SettingsDialect 设置 SQL 方言
type SettingsDialect interface {
	SelectByKey(key string) (query string, args []any)
	SelectByPrefix(prefix string) (query string, args []any)
	Upsert(s *Setting) (query string, args []any)
	Delete(key string) (query string, args []any)
	SelectAll() (query string, args []any)
	ScanRow(rows *sql.Rows) (*Setting, error)
}

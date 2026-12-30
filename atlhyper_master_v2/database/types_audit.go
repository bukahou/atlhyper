// types_audit.go 审计记录：对象、一条记录、查询条件，与种类和动作的写法。

package database

import "time"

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
	Source       string // web / mcp / ai，cli = 在主控的容器里跑的子命令，AuditSourceSystem = 系统自己做的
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
	// FoldedCount 合起来记的一条代表多少次（从 Timestamp 起的 DurationMs 里）；0 = 就是这一次
	FoldedCount int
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

// AuditActionsByKind 每个种类包含哪些动作；动作名与路由表登记的一致。approve、reject、expire 只有以前的记录里有
var AuditActionsByKind = map[string][]string{
	AuditKindOperation: {"create", "update", "delete", "execute", "revoke", AuditActionChangeEmail, AuditActionReregister, "approve", "reject", "expire"},
	AuditKindRead:      {"read"},
}

// 不是（或不只是）由路由登记的动作与对象：处理函数改写的、系统自己写的
const (
	AuditActionRefuse      = "refuse"       // 拒绝了（合起来记的，见 AuditResourceGuestWrite）
	AuditActionChangeEmail = "change_email" // 换了名单上的邮箱：管理员改的，本人补的，或他在上游换了而新的在名单里；内容见 EmailChange
	AuditActionReregister  = "reregister"   // 管理员让他用原来的邮箱重新注册

	AuditResourceGuestWrite = "guest_write" // 没登录的人要做的写操作，来得太多时合起来记
)

// EmailChange 换邮箱的审计内容：从哪个换到哪个（原来没有的为空串）
type EmailChange struct {
	From string `json:"from"`
	To   string `json:"to"`
}

// AuditSourceSystem 系统自己做的，没有人在动手
const AuditSourceSystem = "system"

// SystemAudit 系统自己做的一件事；detail 是给人看的内容（JSON，可以没有）
func SystemAudit(action, resource, target string, detail []byte) *AuditLog {
	return &AuditLog{Timestamp: time.Now(), Username: "atlhyper", Source: AuditSourceSystem, Action: action, Resource: resource,
		RequestBody: string(detail), StatusCode: 200, Success: true, Target: &AuditTarget{Kind: resource, Name: target}}
}

// 审计的资源类型里属于「设置」的几种（路由登记与变更时间线共用这一份）
const (
	AuditResourceProbeTarget    = "probe_target"    // 探测配置（按集群）
	AuditResourceEntryComponent = "entry_component" // 入口路径上声明的共用组件（按集群）
	AuditResourceSLOTarget      = "slo_target"      // SLO 目标（按集群）
	AuditResourceAlertCondition = "alert_condition" // 告警条件（按集群）
	AuditResourceDetector       = "notify_detector" // 自带检测的开关（不分集群）
	// AuditResourceEnvironmentNotice 自己账号上，总览里「还有几样数据没收到」那一条的「先不管」（按集群）
	AuditResourceEnvironmentNotice = "environment_notice"
	// AuditResourceMachine 一台不在 K8s 里的机器（登记、改、吊销）；AuditResourceMachineToken 它的令牌（换一枚）
	AuditResourceMachine      = "machine"
	AuditResourceMachineToken = "machine_token"
	AuditResourceMachineLogs  = "machine_logs" // 看它的日志
	// AuditResourceMachineProgram 叫它换成新的一版程序；AuditResourceMachineAutoUpdate 主控升级之后自己换（按集群）
	AuditResourceMachineProgram    = "machine_program"
	AuditResourceMachineAutoUpdate = "machine_auto_update"
	AuditResourceAIAutonomy        = "ai_autonomy" // AI 能做到哪一步（不分集群）
	// AuditResourceAIWritingLanguage 后台调查与复盘的写作语言（不分集群）
	AuditResourceAIWritingLanguage = "ai_writing_language"
	// AuditResourceCodeRegistration 代码来源的人工登记（不分集群；旧的按仓库登记记作 github_repo_services，审计里照留）
	AuditResourceCodeRegistration = "code_registration"
	// AuditResourceCodeSnippet / AuditResourceCodeCommit 读了私有仓库的代码片段 / 一个提交的改动（目标：仓库与「提交:路径#行」或提交号；⛔ 不记代码）
	AuditResourceCodeSnippet = "code_snippet"
	AuditResourceCodeCommit  = "code_commit"
)

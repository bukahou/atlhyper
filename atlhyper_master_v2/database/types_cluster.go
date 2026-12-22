// types_cluster.go 集群、集群事件与指令历史。

package database

import "time"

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

// types_aiops.go AIOps 的基线状态、事件与事件名下的各种记录，事件的查询条件与统计。

package database

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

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
	// Clean 事件开着时另外留着的平时（坏起之前的）；没有为 nil
	Clean *AIOpsCleanBaseline
}

// AIOpsCleanBaseline 出事之前的平时；Since 从什么时候坏起（Unix 秒）
type AIOpsCleanBaseline struct {
	EMA, Variance float64
	Since         int64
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
	// HappenedJSON 出了什么事：最近一次与最重一次（aiops.HappenedRecord 的 JSON）；以前的事件为空串
	HappenedJSON string
	// TimesReal 开始、结束按真的坏着的那一段记的（看不出来时才按发现的时刻）；以前的事件为假
	TimesReal bool
	// BlamedJSON 多出来的时间或失败花在哪一个数据库、外部地址上（aiops.DependencyBlame 的 JSON）；看不出为空串
	BlamedJSON string
}

// IsExpected 现在按计划内的中断算：标了计划内、还没转成正常故障（与 repo 里 SQL 的 isExpected 同一个判断）
func (inc *AIOpsIncident) IsExpected() bool {
	return inc.ExpectedKind != "" && inc.ExpectedOverdueAt == nil
}

// 事件的来源（定义在 aiops）
const (
	IncidentSourceDetected  = aiops.IncidentSourceDetected
	IncidentSourceCondition = aiops.IncidentSourceCondition
	IncidentSourceDetector  = aiops.IncidentSourceDetector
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
	// UsualJSON 「比平时差」的那几个数（aiops.WorseThanUsual 的 JSON）；别的信号与旧记录为空
	UsualJSON string
	// MemoryJSON 「内存快到上限」的那几个数与曲线（aiops.MemoryFilling 的 JSON）；别的信号与旧记录为空
	MemoryJSON string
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
	// Among 不为 nil 时只要这几起（空的就一起都没有）
	Among []string
	// ActiveFirst 还没好的（warning / incident）排在前面，其余照旧
	ActiveFirst bool
}

// AIOpsIncidentQueryOpts.Expected 的取值（定义在 aiops）
const (
	ExpectedExclude = aiops.ExpectedExclude
	ExpectedOnly    = aiops.ExpectedOnly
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

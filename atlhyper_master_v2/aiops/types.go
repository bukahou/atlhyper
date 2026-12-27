// atlhyper_master_v2/aiops/types.go
// AIOps 引擎共用的风险评分与状态机类型；依赖图、基线与事件的各个方面在同目录按名字分开的文件里
package aiops

import (
	"time"

	"AtlHyper/atlhyper_master_v2/aiops/severity"
)

// ==================== 风险评分类型 ====================

// EntityRisk 实体风险评分
type EntityRisk struct {
	EntityKey    string  `json:"entityKey"`
	EntityType   string  `json:"entityType"` // "service" | "pod" | "node" | "ingress"
	Namespace    string  `json:"namespace"`
	Name         string  `json:"name"`
	RLocal       float64 `json:"rLocal"`       // Stage 1: 局部风险 [0, 1]
	WTime        float64 `json:"wTime"`        // Stage 2: 时序权重 [0, 1]
	RWeighted    float64 `json:"rWeighted"`    // R_local × W_time
	RFinal       float64 `json:"rFinal"`       // Stage 3: 传播后最终风险 [0, 1]
	RiskLevel    string  `json:"riskLevel"`    // "healthy" | "low" | "medium" | "high" | "critical"
	FirstAnomaly int64   `json:"firstAnomaly"` // 首次异常时间 (Unix, 0 = 无异常)

	// Signals 推高本地风险的异常信号（按 Score 倒序，最多 3 条）；传播得来的风险没有本地信号
	Signals []RiskSignal `json:"signals,omitempty"`
}

// RiskSignal 实体风险的触发信号（时间线与 AI 上下文用它说清「是什么推上去的」）
type RiskSignal struct {
	Metric string  `json:"metric"`
	Score  float64 `json:"score"`
	Detail string  `json:"detail"`           // 已渲染好的人可读文本
	Reason string  `json:"reason,omitempty"` // 原因码（AnomalyResult.Reason）；没有为空
	// ModelDetail 交给模型的写法（DescribeAnomalyForModel）；没有单独的写法时为空
	ModelDetail string `json:"-"`
	// Usual 「持续变差」的那几个数（现在、平时、从什么时候起）；别的信号为 nil
	Usual *WorseThanUsual `json:"usual,omitempty"`
	// Rollout 「发布卡住」的几个数；别的信号为 nil
	Rollout *StuckRollout `json:"-"`
	// NoPods 要几个副本、却一个 Pod 都没有；别的信号为 nil
	NoPods *NoPods `json:"-"`
	// Memory 「内存快到上限」的几个数与曲线；别的信号为 nil
	Memory *MemoryFilling `json:"-"`
	// Level 现在多少、平时多少（错误率、延迟、请求数、错误日志）；写不出数的信号为 nil
	Level *SignalLevel `json:"-"`
	// Value 现在的数、Normal 平时的（按绝对阈值判的是那条线），按这项指标自己的单位；不是和平时比出来的信号都为 0
	Value  float64 `json:"-"`
	Normal float64 `json:"-"`
	// OwnFault 它调用的服务早就坏着，它后来才自己坏的（sustained.Finding.OwnFault）
	OwnFault bool `json:"-"`
}

// ForModel 这条信号交给模型的原文（没有单独的写法时就是 Detail）
func (s RiskSignal) ForModel() string { return orDetail(s.ModelDetail, s.Detail) }

// orDetail 给模型的写法为空时退回给人的原文（两者相同、或旧记录没有单独的写法）
func orDetail(model, detail string) string {
	if model != "" {
		return model
	}
	return detail
}

// AnomaliesNamed 说「有几个对象有异常信号」时点名几个
const AnomaliesNamed = 3

// ClusterRisk 集群整体风险
type ClusterRisk struct {
	ClusterID     string        `json:"clusterId"`
	Risk          float64       `json:"risk"`          // [0, 100]
	Level         string        `json:"level"`         // "healthy" | "low" | "warning" | "critical"
	TopEntities   []*EntityRisk `json:"topEntities"`   // 风险最高的 Top 5 实体
	TotalEntities int           `json:"totalEntities"` // 图中总实体数
	AnomalyCount  int           `json:"anomalyCount"`  // 当前异常实体数
	// Anomalies 异常实体里风险最高的几个（最多 AnomaliesNamed 个；TopEntities 里还有只是被传到风险的，不能当异常说）
	Anomalies []*EntityRisk `json:"-"`
	UpdatedAt int64         `json:"updatedAt"`
	// Series 最近 1 小时每分钟的风险分（查询层补上；引擎内部不填）
	Series []RiskPoint `json:"series"`
}

// EntityRiskDetail 实体风险详情
type EntityRiskDetail struct {
	EntityRisk
	Metrics     []*AnomalyResult   `json:"metrics"`     // 各指标异常详情
	Propagation []*PropagationPath `json:"propagation"` // 传播路径
	// CausalTree 依赖图上的上下游异常实体（以这个实体为中心沿边展开）；与它没有边的同期异常不在这里
	CausalTree []*CausalTreeNode `json:"causalTree,omitempty"`
}

// CausalTreeNode 因果树节点（以查询实体为中心，按依赖图展开）
type CausalTreeNode struct {
	EntityKey  string            `json:"entityKey"`
	EntityType string            `json:"entityType"`
	RFinal     float64           `json:"rFinal"`
	EdgeType   string            `json:"edgeType,omitempty"`
	Direction  string            `json:"direction,omitempty"` // "upstream" | "downstream"
	Metrics    []*AnomalyResult  `json:"metrics,omitempty"`
	Children   []*CausalTreeNode `json:"children,omitempty"`
}

// PropagationPath 风险传播路径
type PropagationPath struct {
	From     string `json:"from"`
	To       string `json:"to"`
	EdgeType string `json:"edgeType"`
	// Contribution 这条依赖让 To 的风险分多出的部分（与评分同一个算法：To 的最终分减自身分，按各依赖的加权项占比分到各条；
	// 自身分高过传播项时为 0）。DependencyRisk 依赖（From）本身的最终风险分
	Contribution   float64 `json:"contribution"`
	DependencyRisk float64 `json:"dependencyRisk"`
}

// RiskLevel 从 R_final 映射到风险等级
func RiskLevel(rFinal float64) string {
	switch {
	case rFinal >= 0.8:
		return "critical"
	case rFinal >= 0.6:
		return "high"
	case rFinal >= 0.4:
		return "medium"
	case rFinal >= 0.2:
		return "low"
	default:
		return "healthy"
	}
}

// ClusterRiskLevel 从 ClusterRisk 映射到等级
func ClusterRiskLevel(risk float64) string {
	switch {
	case risk >= 80:
		return "critical"
	case risk >= 50:
		return "warning"
	case risk >= 20:
		return "low"
	default:
		return "healthy"
	}
}

// ==================== 状态机类型 ====================

// EntityState 实体当前状态
type EntityState string

const (
	StateHealthy  EntityState = "healthy"
	StateWarning  EntityState = "warning"
	StateIncident EntityState = "incident"
	StateRecovery EntityState = "recovery"
	StateStable   EntityState = "stable"
)

// StateMachineEntry 状态机条目（每个主体一个）
type StateMachineEntry struct {
	ClusterID    string      `json:"clusterId"`
	SubjectKey   string      `json:"subjectKey"`
	CurrentState EntityState `json:"currentState"`
	IncidentID   string      `json:"incidentId"`
	// ConditionMetSince 当前出口条件开始连续满足的时刻（Unix 秒），0 表示没有条件在计时；
	// ConditionTarget 是该条件通往的状态：同一状态有两个出口时，各计各的时
	ConditionMetSince int64       `json:"conditionMetSince"`
	ConditionTarget   EntityState `json:"conditionTarget,omitempty"`
	// EscalationMetAt 最近一次够得上升级的时刻（Unix 秒，只在内存里）：升级的计时容许短暂掉下来（statemachine 的 dropHold）
	EscalationMetAt int64   `json:"-"`
	LastRFinal      float64 `json:"lastRFinal"`
	LastEvaluatedAt int64   `json:"lastEvaluatedAt"`
	// RecoveryStartedAt 进入恢复观察期的时刻（Unix 秒），0 表示不在观察期。
	// 与 ConditionMetSince 分开：后者在每次评估「没有出口条件满足」时清零，不能用来计观察期。
	RecoveryStartedAt int64 `json:"recoveryStartedAt,omitempty"`

	// 以下随事件走，重启后从库里取回（见 core/restore.go 的 reloadActiveIncidents）
	ReachedIncident bool    `json:"reachedIncident"` // 是否升级到过「事件中」：决定观察期长短与复发是否立即生效
	PeakRisk        float64 `json:"peakRisk"`        // 事件至今的最高风险
	Severity        string  `json:"severity"`        // 峰值严重度，只升不降
	Recurrence      int     `json:"recurrence"`      // 复发次数
	// RootCause 事件的根因实体（故障链的源头）：建事件时的领头；之后只有开始出问题更早的成员成了领头才换
	RootCause string `json:"rootCause"`
	// RootOnset 源头开始出问题的时刻（Unix 秒，取风险评分器记下的首次异常）；0 = 不知道（此时源头不换）
	RootOnset int64 `json:"rootOnset,omitempty"`
	// OccurrenceTimes 近 24 小时内每次「发生」的时刻（Unix 秒）：建事件 + 每次复发
	OccurrenceTimes []int64 `json:"occurrenceTimes,omitempty"`
	// GoneSince 主体从评估里消失（对象已删除）的起始时刻（Unix 秒），0 = 本轮还在。
	// 连续消失满一段时间才认定已删除，避免一次不完整的快照被当成删除
	GoneSince int64 `json:"goneSince,omitempty"`
	// EpisodeStartedAt 这一轮异常开始的时刻（Unix 秒）：建事件或最近一次复发。
	// 不从 OccurrenceTimes 推：那里只留 24 小时，持续更久的异常会丢掉起点
	EpisodeStartedAt int64 `json:"episodeStartedAt,omitempty"`
	// NoticedAt 这一轮的风险从哪一刻起过线（Unix 秒）。服务真的坏起的时刻（EpisodeStartedAt）按每分钟的数定，请求少的会差几分钟，
	// 别的对象按秒看：归到谁下面、谁和谁一起坏的，拿同一种时刻比。只在内存里，0 = 用 EpisodeStartedAt
	NoticedAt int64 `json:"-"`
	// WorsenedAt 到现在这个严重度的时刻（Unix 秒）：开立，或最近一次升高。0 = 不知道（复发、重启之后）；只在内存里
	WorsenedAt int64 `json:"-"`

	// 以下只在内存里（重启后从空开始：第一轮不按缺口判）
	// LastFreshAt 最近一次这个主体的依据都采到了的评估时刻（Unix 秒；只是没有新请求的也算）。
	// 下一次能判时离它超过容许的缺口，正在计的保持期从那一轮重新计
	LastFreshAt int64 `json:"-"`
	// EvidenceGaps 这一轮主体所依据、采集断了的来源（事件详情与 AI 上下文的「这一项证据不足」）；没有为 nil
	EvidenceGaps []EvidenceGap `json:"-"`
	// NewEvidenceSinceOpen 开立（或最近一次复发）之后见到过新的依据：低流量服务新的失败、被连带的对象变多。
	// 低流量服务的失败信号撑着的事件要有它（或别的信号自己够升级）才升级；只在内存里，重启后从无记起（等下一个新依据）
	NewEvidenceSinceOpen bool `json:"-"`
	// SeverityCapNoted 这起事件的严重度封顶已经记过一条（每起只记一次）；只在内存里，重启后由落库那一侧按时间线去重
	SeverityCapNoted bool `json:"-"`
	// Expected 这一起现在是计划内的中断，ExpectedClosable 确认恢复后能不能关；每次评估前按引擎的登记取
	Expected         bool `json:"-"`
	ExpectedClosable bool `json:"-"`
}

// RiskCleared 风险低于它算回落：警告 / 事件中 → 恢复观察
const RiskCleared = 0.15

// SeverityFromRisk 从 R_final 映射严重度
func SeverityFromRisk(rFinal float64) string {
	switch {
	case rFinal >= 0.9:
		return severity.Critical
	case rFinal >= 0.7:
		return severity.High
	case rFinal >= 0.5:
		return severity.Medium
	default:
		return severity.Low
	}
}

// RiskPoint 集群风险分的一点（每分钟一点，0–100）
type RiskPoint struct {
	At    time.Time `json:"at"`
	Score float64   `json:"score"`
}

// atlhyper_master_v2/aiops/types.go
// AIOps 引擎共用类型定义
package aiops

import (
	"fmt"
	"math"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/budget"
	"AtlHyper/atlhyper_master_v2/aiops/severity"
	"AtlHyper/model_v3/cluster"
)

// ==================== 依赖图类型 ====================

// GraphNode 图节点
type GraphNode struct {
	Key       string            `json:"key"`  // "default/service/api-server"
	Type      string            `json:"type"` // "ingress" | "service" | "pod" | "node"
	Namespace string            `json:"namespace"`
	Name      string            `json:"name"`
	Metadata  map[string]string `json:"metadata,omitempty"`
}

// GraphEdge 图边
type GraphEdge struct {
	From   string  `json:"from"`   // source node key
	To     string  `json:"to"`     // target node key
	Type   string  `json:"type"`   // "routes_to" | "calls" | "runs_on" | "selects"（归并用的那一份图另有 "logs_from"）
	Weight float64 `json:"weight"` // 边权重 (默认 1.0)
	// LastSeen calls 边：最后一次见到这个调用的时刻（依赖图管理器按拓扑查到的时刻记，上游沿用旧拓扑不续期）；别的边、改版前存下的图为 nil
	LastSeen *time.Time `json:"lastSeen,omitempty"`
	// Idle calls 边：超过 CallsIdleAfter 没见到这个调用（最近没调用）：图上留着，不参与风险传播；重新见到即恢复
	Idle bool `json:"idle,omitempty"`
}

// CallsIdleAfter 服务之间的调用多久没见到算「最近没调用」（与依赖图管理器保留调用关系的查询窗口是同一个数）
const CallsIdleAfter = 1 * time.Hour

// InUse 这条边算不算在用：最近没调用的 calls 边（Idle）不算。风险传播、按依赖路径归组、被连带对象、因果树、
// 链路追踪都只走在用的边（图的邻接表也只收在用的边，见 RebuildIndex）
func (e *GraphEdge) InUse() bool { return !e.Idle }

// DependencyGraph 依赖图
type DependencyGraph struct {
	ClusterID string                `json:"clusterId"`
	Nodes     map[string]*GraphNode `json:"nodes"`
	Edges     []*GraphEdge          `json:"edges"`
	UpdatedAt time.Time             `json:"updatedAt"`

	// 内部索引（不序列化）
	adjacency map[string][]string `json:"-"` // 正向邻接表: from -> [to...]
	reverse   map[string][]string `json:"-"` // 反向邻接表: to -> [from...]
}

// NewDependencyGraph 创建空依赖图
func NewDependencyGraph(clusterID string) *DependencyGraph {
	return &DependencyGraph{
		ClusterID: clusterID,
		Nodes:     make(map[string]*GraphNode),
		Edges:     make([]*GraphEdge, 0),
		UpdatedAt: time.Now(),
		adjacency: make(map[string][]string),
		reverse:   make(map[string][]string),
	}
}

// AddNode 添加节点
func (g *DependencyGraph) AddNode(key, typ, namespace, name string, metadata map[string]string) {
	if _, exists := g.Nodes[key]; exists {
		return
	}
	g.Nodes[key] = &GraphNode{
		Key:       key,
		Type:      typ,
		Namespace: namespace,
		Name:      name,
		Metadata:  metadata,
	}
}

// AddEdge 添加边
func (g *DependencyGraph) AddEdge(from, to, typ string, weight float64) {
	g.Edges = append(g.Edges, &GraphEdge{
		From:   from,
		To:     to,
		Type:   typ,
		Weight: weight,
	})
}

// RebuildIndex 重建邻接表索引：只收在用的边（GraphEdge.InUse）；边的 Idle 变了要重建
func (g *DependencyGraph) RebuildIndex() {
	g.adjacency = make(map[string][]string)
	g.reverse = make(map[string][]string)
	for _, edge := range g.Edges {
		if !edge.InUse() {
			continue
		}
		g.adjacency[edge.From] = append(g.adjacency[edge.From], edge.To)
		g.reverse[edge.To] = append(g.reverse[edge.To], edge.From)
	}
}

// Adjacency 正向邻接表（只有在用的边）：按依赖路径归组、因果树、链路追踪用
func (g *DependencyGraph) Adjacency() map[string][]string {
	return g.adjacency
}

// Reverse 反向邻接表（只有在用的边）
func (g *DependencyGraph) Reverse() map[string][]string {
	return g.reverse
}

// TraceResult 链路追踪结果
type TraceResult struct {
	Nodes []*GraphNode `json:"nodes"`
	Edges []*GraphEdge `json:"edges"`
	Depth int          `json:"depth"`
}

// DiffResult 图变更结果
type DiffResult struct {
	AddedNodes   []string
	RemovedNodes []string
	AddedEdges   []*GraphEdge
	RemovedEdges []*GraphEdge
}

// ==================== 基线类型 ====================

// BaselineState 基线状态（每个实体-指标对）
type BaselineState struct {
	ClusterID       string  `json:"clusterId"`
	EntityKey       string  `json:"entityKey"`
	MetricName      string  `json:"metricName"`
	EMA             float64 `json:"ema"`
	Variance        float64 `json:"variance"`
	Count           int64   `json:"count"`
	ConsecutiveZero int64   `json:"consecutiveZero"` // 连续零值计数（快速冷启动用）
	UpdatedAt       int64   `json:"updatedAt"`

	// 冷启动期连续超硬线的一段（只在内存里，不落库：重启后从头数，最多晚 ColdStartBreachSpan 报）。
	// 不超线时三项都为 0
	BreachSince  int64 `json:"-"` // 这一段第一个超线点的时刻
	BreachLastAt int64 `json:"-"` // 这一段最后一个超线点的时刻
	BreachPoints int64 `json:"-"` // 这一段里时刻各不相同的超线点数
}

// AnomalyResult 异常检测结果
type AnomalyResult struct {
	EntityKey    string  `json:"entityKey"`
	MetricName   string  `json:"metricName"`
	CurrentValue float64 `json:"currentValue"`
	Baseline     float64 `json:"baseline"`
	Deviation    float64 `json:"deviation"`
	Score        float64 `json:"score"`
	IsAnomaly    bool    `json:"isAnomaly"`
	DetectedAt   int64   `json:"detectedAt"`

	// AbsoluteBreach 表示该值触碰了绝对阈值（见 AbsoluteThresholds），
	// 与统计偏离无关。上层可据此区分「相对常态异常」与「无论常态如何都不可接受」。
	AbsoluteBreach bool `json:"absoluteBreach,omitempty"`

	// Detail 人可读的证据（确定性异常由提取器填写，如 event 原文 / 容器原因）；
	// 统计异常留空，由 DescribeAnomaly 按当前值 / 基线 / 偏离渲染
	Detail string `json:"detail,omitempty"`
	// ModelDetail 同一条证据交给模型的写法（原因码经 ReasonForModel：K8s 原因名原样，自己的码带说法）；
	// 没有单独的写法时为空（读的一方退回 Detail）。由提取器与 Detail 用同一个模板写出，⛔ 不从 Detail 的文字里转
	ModelDetail string `json:"-"`
	// Reason 原因码（K8s 的枚举等），与 Detail 分开给：要按原因显示、归类的地方读它，⛔ 不从 Detail 的文字里取
	Reason string `json:"reason,omitempty"`
	// Note 附注（如 Pod 正在被删除），DescribeAnomaly 接在原文后面；不影响是否异常与分数
	Note string `json:"note,omitempty"`
	// SourceKey 这条信号读自哪个服务（服务实体键），与 EntityKey 不同时说明它是从链路里另一个名字（改名前后、同一工作负载的
	// 另一个链路名）换到这个实体上的（correlator.ServiceTargets）；没换过为空。判「同一批请求」「低流量」按它读那一行
	SourceKey string `json:"sourceKey,omitempty"`
}

// ReadingKey 这条信号读自的服务键：换过实体的给原来的服务键，否则就是 EntityKey
func (a *AnomalyResult) ReadingKey() string {
	if a.SourceKey != "" {
		return a.SourceKey
	}
	return a.EntityKey
}

// ReasonPodTerminating 原因码：Pod 正在被删除（K8s 没有这个原因，取 kubectl 状态一列的叫法，与 Pod 的显示状态同一个值）
const ReasonPodTerminating = cluster.PodStatusTerminating

// EntityBaseline 实体基线汇总（API 响应）
type EntityBaseline struct {
	EntityKey string           `json:"entityKey"`
	States    []*BaselineState `json:"states"`
	Anomalies []*AnomalyResult `json:"anomalies"`
}

// MetricDataPoint 指标数据点
type MetricDataPoint struct {
	EntityKey  string
	MetricName string
	Value      float64
	// Repeat 这一点与上一次是同一份读数（如服务统计的请求没有更新）：沿用上一次的判定，不学进基线
	Repeat bool
}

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

// ExtractEntityType 从 entityKey 提取实体类型
// key 格式: "namespace/type/name"
func ExtractEntityType(entityKey string) string {
	parts := splitEntityKey(entityKey)
	if len(parts) >= 2 {
		return parts[1]
	}
	return ""
}

// splitEntityKey 分割 entityKey
func splitEntityKey(key string) []string {
	var parts []string
	start := 0
	for i, c := range key {
		if c == '/' {
			parts = append(parts, key[start:i])
			start = i + 1
		}
	}
	parts = append(parts, key[start:])
	return parts
}

// ==================== 常量 ====================

const (
	ColdStartMinCount      = 100   // 前 100 个数据点只学习不告警
	ColdStartZeroFastTrack = 10    // 零值计数器快速通道：连续 10 个零值即可结束冷启动
	DefaultAlpha           = 0.033 // α = 2/(60+1), 窗口 60 个采样点
	AnomalyThreshold       = 3.0   // 3σ 规则
	SigmoidK               = 2.0   // sigmoid 斜率

	// MaxDeviation σ（取了下限之后）为 0 时的偏离度哨兵值。
	// σ=0 意味着该指标至今从未波动过、且下限也是 0（平时值是 0 的计数类，或不设下限的累计重启次数），此时任何变化在统计上都无穷显著
	// （z = Δ/0）。用有限哨兵表达而非 math.Inf：Inf 会破坏 JSON 序列化，
	// 且在 sigmoid 中无意义。取值远超 AnomalyThreshold，sigmoid 饱和为 1.0。
	// 典型场景：restart_count 长期为 0，首次非零必须告警（零值快速通道）。
	MaxDeviation = 100.0

	// AbsoluteBreachScore 触碰绝对阈值时的分数下限。
	//
	// 光标记 AbsoluteBreach 不够：风险评分按 rLocal += weight × score 加权，
	// 而硬线场景的统计偏离天然很低（压测实测 CPU 98%、基线被养到 60% 时
	// 仅 1.9σ → sigmoid 得 0.0998，× 权重 0.20 = 0.02），
	// 而 incident 触发线是 R_final > 0.5 —— 不给分就只是个红色标签。
	//
	// 取 0.6：对应 RiskLevel 的 "high" 档。含义是「触线本身即为高风险」，
	// 但不直接顶到 critical —— 留出余量让「超得更多」和「多指标同时超」
	// 能继续往上叠，避免所有硬线告警都是同一个分数。
	AbsoluteBreachScore = 0.6
)

// 冷启动期的硬线：统计检测要学满 ColdStartMinCount 个点才判，硬线不看基线，从第一个点起就判，但要防抖——
// 连续超线（相邻两个超线点相隔不超过 ColdStartBreachMaxGap）、时刻各不相同的点至少 ColdStartBreachPoints 个、
// 从第一个到最后一个至少跨 ColdStartBreachSpan 才报。启动时几十秒的正常高负载不报；持续超线按 10 秒一份快照约 1 分钟报出。
// 学满之后的硬线照旧当场判（不防抖）
const (
	ColdStartBreachPoints = 3
	ColdStartBreachSpan   = 60 * time.Second
	// ColdStartBreachMaxGap 两个超线点之间断开超过它就从头数（快照 10 秒一份，容得下几份没到）
	ColdStartBreachMaxGap = 90 * time.Second
)

// AbsoluteThresholds 绝对阈值兜底：超过即判异常，不看基线。
//
// 为什么需要（2026-08-29 压测实证）：EMA 窗口约 60 个采样点（≈40 分钟），
// 负载在数小时内渐进爬升时，每一步都落在 3σ 内，而每一步又同时抬高 EMA 与
// 方差 —— 温水煮青蛙。实测一个节点 CPU 达 98%、gateway p99 达 2094ms，
// AIOps 全程判 healthy，压测期零 incident。
//
// 纯统计方法优雅，但一个 SRE 平台不该在节点 CPU 98% 时说「健康」。
// 工业界标准做法是双轨：统计检测发现「与常态不同」，静态阈值兜住
// 「无论常态如何都不可接受」。二者互补，不可互相替代。
//
// 取值原则：只为「越界即有害」的指标设线，且取值保守到不会误报 ——
// 宁可漏报也不能让告警变成噪音。计数类指标（restart_count 等）
// 本身零基线灵敏，交给统计通道即可，不在此列。
//
// ⚠️ 阈值的单位必须与提取出的指标值一致（提取在 baseline/extractor*.go）：
// 资源与压力类按百分数（0-100），APM 错误率按比率（0-1）。串联测试见 baseline/unit_chain_test.go
var AbsoluteThresholds = map[string]float64{
	"cpu_usage":      90,   // 百分数：持续 90% 以上调度延迟已显著
	"memory_usage":   90,   // 百分数：逼近 OOM
	"disk_usage":     90,   // 百分数：留给运维的反应窗口
	"psi_cpu":        50,   // 百分数：一半时间在等 CPU
	"psi_memory":     30,   // 百分数：内存失速比 CPU 更早致命
	"psi_io":         50,   // 百分数
	"apm_error_rate": 0.05, // 比率：5% 请求失败对用户已明显可感
	// 个数：有一个连接池占满（在用到上限且有请求排队）就是异常，不看平时
	"db_pool_saturated": 1,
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
	LastRFinal        float64     `json:"lastRFinal"`
	LastEvaluatedAt   int64       `json:"lastEvaluatedAt"`
	// RecoveryStartedAt 进入恢复观察期的时刻（Unix 秒），0 表示不在观察期。
	// 与 ConditionMetSince 分开：后者在每次评估「没有出口条件满足」时清零，不能用来计观察期。
	RecoveryStartedAt int64 `json:"recoveryStartedAt,omitempty"`

	// 以下随事件走，重启后从库里取回（见 core/engine.go 的 reloadActiveIncidents）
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

// ==================== 主体与事件变化 ====================

// SubjectRisk 一个主体在本轮评估中的风险。
// 主体是状态机与事件的单位：有上级工作负载的 Pod 归到工作负载，其余实体的主体就是自身。
type SubjectRisk struct {
	SubjectKey string
	RFinal     float64       // = Lead.RFinal
	Lead       *EntityRisk   // 风险最高的成员
	Members    []*EntityRisk // RFinal > 0 的成员，按风险从高到低（含 Lead）
	// Evidence 这一轮有没有新证据撑着的那一份；nil = 证据全部是新的（见 SubjectEvidence）
	Evidence *SubjectEvidence
	// Serving 主体是工作负载、这一轮真采到它时的副本数（严重度封顶按它判，见 Severity）；别的主体、没采到或沿用上一轮的为 nil
	Serving *WorkloadReplicas
}

// TransitionKind 事件变化的种类
type TransitionKind string

const (
	TransitionCreated         TransitionKind = "created"          // 健康 → 警告
	TransitionEscalated       TransitionKind = "escalated"        // 警告 → 事件中
	TransitionSeverityRaised  TransitionKind = "severity_raised"  // 严重度升高一档以上
	TransitionRecoveryStarted TransitionKind = "recovery_started" // → 恢复观察
	TransitionRecurred        TransitionKind = "recurred"         // 恢复观察 → 警告
	TransitionClosed          TransitionKind = "closed"           // 观察期满
	TransitionClosedStale     TransitionKind = "closed_stale"     // 失联关闭
	// TransitionConditionMatched 告警条件命中了已有进行中事件的对象：并进那起事件（不改状态、不另开、不另发通知）
	TransitionConditionMatched TransitionKind = "condition_matched"
	// TransitionSeverityCapped 严重度被封顶（风险已到更高一档，见 SubjectRisk.Severity）：只记一条时间线，不改状态、不发给订阅者；
	// 每起事件第一次封住时发一次
	TransitionSeverityCapped TransitionKind = "severity_capped"
	// TransitionExpectedOverdue 计划内的中断转成正常故障（原因在 Overdue）：状态不变，从这时起通知、调查、统计都按正常故障
	TransitionExpectedOverdue TransitionKind = "expected_overdue"
)

// IncidentTransition 一次事件变化，由引擎发给订阅者（AI 后台分析、通知）
type IncidentTransition struct {
	Kind            TransitionKind
	IncidentID      string
	ClusterID       string
	SubjectKey      string
	RootCause       string   // 根因实体（故障链的源头，由状态机定）
	Members         []string // 本轮有风险的成员实体键
	FromState       EntityState
	ToState         EntityState
	Severity        string // 峰值严重度
	RFinal          float64
	PeakRisk        float64
	Recurrence      int
	Occurrences24h  int // 近 24 小时内的发生次数（含本次）
	ReachedIncident bool
	// EpisodeStartedAt 这一轮异常开始的时刻（建事件或最近一次复发）；通知里的开始时间与持续时间按它算
	EpisodeStartedAt time.Time
	// SubjectGone 这次进入恢复观察是因为主体的对象已被删除（不是风险回落）
	SubjectGone bool
	// ProbeOKAt 进入恢复观察：看探测连续失败的条件与自带检测开的事件，失败之后第一次打得开的那次探测（服务恢复按它）；
	// 其余为零
	ProbeOKAt time.Time
	// PreviousSeverity 这次变化把严重度升高了（严重度升档，或复发 / 升级时一起升的）：升高之前的那一档；没升高为空
	PreviousSeverity string
	// PreviousIncidentID 建事件（与紧接着的升级）：恢复后稳定够久又出问题、另开的这一起接在哪一起后面；其余为空
	PreviousIncidentID string
	// NextIncidentID 关闭：恢复后稳定够久又出问题，另开了这一起，旧的到此结束；其余为空
	NextIncidentID string
	// StableSeconds 与 NextIncidentID 一起：从恢复到新的一段开始稳定了多久
	StableSeconds int64
	// Condition 告警条件开立 / 推进的事件：哪条条件、现在的值（通知按它写，⛔ 不从文字里取）；状态机的变化为 nil
	Condition *ConditionTrigger
	// Detector 自带检测（从外面打不开、证书快到期）开立 / 推进的事件：哪一项、哪个域名、现在的值；其余为 nil
	Detector *DetectorTrigger
	// Problem 这一轮风险说明的是什么问题（与事件页的主证据同一个判断）；引擎发给订阅者前按主体风险补上，关闭类为 nil
	Problem *IncidentProblem
	// WeakOpening 建事件：开立时只有一个弱信号撑着（SubjectRisk.OnlyOneWeakSignal），开立时不自动调查；其余变化为 false
	WeakOpening bool
	// SeverityCap severity_capped：封在哪一档、风险本来该到哪一档、为什么、当时的副本数；其余变化为 nil
	SeverityCap *SeverityCap
	// ClearedAt 进入恢复观察：风险最后一次降到清除门槛以下、一直保持到这次变化的那一刻（对象删除的为开始不在的那一刻，
	// 告警条件为回到线内的那一刻）；其余为零
	ClearedAt time.Time
	// Expected 这起事件现在是计划内的中断：不通知、不自动调查、不写复盘。建事件时由开的一方带上，之后的变化由引擎补上；不是（含转过的）为 nil
	Expected *ExpectedInterruption
	// Overdue expected_overdue：原来算哪一种计划内、为什么转；其余变化为 nil
	Overdue *ExpectedOverdueDetail
	At      time.Time
}

// AnomalyEndedAt 这一轮异常结束的时刻，与开始对称：开始扣回了建事件要持续的时间，结束也扣回清除保持期。
// 事件时长、出问题的各段、通知里的结束时刻都按它；不知道回落时刻时为 At
func (t IncidentTransition) AnomalyEndedAt() time.Time {
	if !t.ClearedAt.IsZero() && t.ClearedAt.Before(t.At) {
		return t.ClearedAt
	}
	return t.At
}

// NodeReboot 一台节点的一次重启（变更记录器按开机编号 / 内核版本比出来的，见 changes 模块）
type NodeReboot struct {
	ClusterID string
	Node      string
	// At 重启后回来的时刻：Ready 条件变成 True 的时刻；取不到时为发现的那一份快照的时刻
	At time.Time
	// KernelFrom / KernelTo 重启前后的内核版本；没变时两者相同，不知道时为空串
	KernelFrom, KernelTo string
}

// KernelChanged 这次重启换了内核
func (r NodeReboot) KernelChanged() bool {
	return r.KernelFrom != "" && r.KernelTo != "" && r.KernelFrom != r.KernelTo
}

// IncidentProblem 一个问题：证据信号类型（Signal*）+ 原因码（容器异常是 K8s 原因，工作负载不可用是百分比，Job 失败是失败原因；可为空）
type IncidentProblem struct {
	Signal string
	Reason string
}

// DetectorTrigger 一项自带检测这一次的判断（通知与时间线用）
type DetectorTrigger struct {
	Key    string // model.DetectorKey：probe_unreachable / cert_expiring
	Target string // 域名
	// Value 这一次判断时的值：连续失败次数 / 证书剩余天数
	Value int
}

// IncidentDetector 开立事件的自带检测（事件列表与详情的「来自」）
type IncidentDetector struct {
	Key    string `json:"key"`
	Target string `json:"target"`
}

// ConditionTrigger 一条告警条件这一次的判断（通知与时间线用）
type ConditionTrigger struct {
	ID         string
	Name       string
	Metric     string
	Op         string // gt / lt
	Threshold  float64
	Unit       string
	Value      float64 // 这一次判断时的值（过线时是最过线的那个对象的值）
	ForSeconds int
}

// ==================== 拓扑归并 ====================

// LinkPathStep 归组依据路径上的一步：从受影响事件的成员沿依赖走到源头事件的成员
type LinkPathStep struct {
	EntityKey string `json:"entityKey"`
	Edge      string `json:"edge"` // 到达这一步经过的边：""（起点）/ calls / selects / runs_on / routes_to / logs_from
	// Name、Environment 显示用（EntityLabel）：读出时按 EntityKey 填，不依赖库里存的
	Name        string `json:"name"`
	Environment string `json:"environment"`
}

// LabelPath 按各步的实体键填上显示用的名字与环境（就地改）
func LabelPath(path []LinkPathStep) {
	for i := range path {
		path[i].Name, path[i].Environment = EntityLabel(path[i].EntityKey)
	}
}

// IncidentLink 受影响事件归到源头事件
type IncidentLink struct {
	ClusterID      string         `json:"clusterId"`
	IncidentID     string         `json:"incidentId"`     // 受影响事件
	Subject        string         `json:"subject"`        // 受影响事件的主体（通知里列影响范围用）
	RootIncidentID string         `json:"rootIncidentId"` // 源头事件；空 = 解除关联
	Path           []LinkPathStep `json:"path"`
	At             time.Time      `json:"at"`
}

// ==================== 事件类型 ====================

// Incident 事件
type Incident struct {
	ID          string      `json:"id"`
	ClusterID   string      `json:"clusterId"`
	State       EntityState `json:"state"`
	Severity    string      `json:"severity"`    // 峰值严重度：只升不降，关闭后保留
	Subject     string      `json:"subject"`     // 主体键 "<ns>/<类型>/<名字>"：工作负载，或实体自身
	SubjectType string      `json:"subjectType"` // 由 Subject 解析：deployment / statefulset / daemonset / cronjob / job / pod / service / node / ingress / logs
	// SubjectNamespace / SubjectName 由 Subject 解析，页面直接显示；集群级对象（节点）的命名空间为空串
	SubjectNamespace string  `json:"subjectNamespace"`
	SubjectName      string  `json:"subjectName"`
	RootCause        string  `json:"rootCause"` // 根因实体（故障链的源头）：建事件时风险最高的成员；之后只有开始出问题更早的成员才取代它
	PeakRisk         float64 `json:"peakRisk"`
	// PeakRiskLevel 峰值风险的等级（与实体风险同一分档，见 RiskLevel），出接口时填，前端只按它上色
	PeakRiskLevel string `json:"peakRiskLevel"`
	// RiskBasis 峰值风险与成员风险的来历（RiskBasisOf）：severity 时风险是按严重度换算的常数，页面不当风险显示，写严重度
	RiskBasis   string     `json:"riskBasis"`
	StartedAt   time.Time  `json:"startedAt"`
	EscalatedAt *time.Time `json:"escalatedAt"` // 首次升级到「事件中」的时刻；从未升级为 null
	ResolvedAt  *time.Time `json:"resolvedAt"`
	CloseReason string     `json:"closeReason"` // "" 未关闭 / "recovered" 观察期满 / "stale" 失联
	DurationS   int64      `json:"durationS"`
	Recurrence  int        `json:"recurrence"`
	Summary     string     `json:"summary"`
	CreatedAt   time.Time  `json:"createdAt"`
	// Source detected（系统自己发现）/ condition（告警条件过线）/ detector（自带检测：从外面打不开、证书快到期）；
	// ConditionID 是开立它的条件，Detector 是开立它的那项自带检测（其余来源为 null）
	Source      string            `json:"source"`
	ConditionID string            `json:"conditionId"`
	Detector    *IncidentDetector `json:"detector"`
	// Expected 计划内的中断：哪一种、叫什么、到什么时候没恢复就转成正常故障、转的时刻；不是计划内开的为 null
	Expected *IncidentExpected `json:"expected"`
	// ConditionName 条件的名字（查询层补；条件已删除为空串）
	ConditionName string `json:"conditionName"`
	// ConditionHidden 条件开的事件，看的人没有通知设置的权限：名字与阈值不给（ConditionName 为空串，不是条件已删除）
	ConditionHidden bool `json:"conditionHidden"`
	// PostmortemStatus 复盘状态（查询层补）：none / draft / confirmed / skipped；事件还在进行为空串
	PostmortemStatus string `json:"postmortemStatus"`

	// 拓扑归并（当前有效的关联）
	RootIncidentID string            `json:"rootIncidentId"` // 受影响事件：归到的源头；否则空串
	Root           *IncidentLinkRef  `json:"root"`           // 受影响事件：源头的摘要（详情里带路径）；否则 nil
	LinkedCount    int               `json:"linkedCount"`    // 源头事件：归到它下面的受影响事件数；否则 0
	Impacted       []IncidentLinkRef `json:"impacted"`       // 源头事件：受影响事件（列表只在 grouped 时给，详情总是给，带路径）

	// Owner 处理人（查询层从处理流程模块补上）；没人认领为 null
	Owner *IncidentOwner `json:"owner"`
	// OwnerVersion 处理人版本（查询层补）：认领、转交、接手、放手各前进一次；认领 / 转交 / 放手要带上看到的这个数，
	// 期间别人改过处理人时按冲突拒绝。从没改过处理人（含改版前的事件）、没接处理流程时为 0
	OwnerVersion int64 `json:"ownerVersion"`
	// OwnerStatus 处理人一栏显示哪种：claimed 有人认领 / unclaimed 进行中没人认领 /
	// plan_recovered 没人认领、按方案恢复（方案执行过、达标，事件在那之后恢复）/
	// plan_unclear 没人认领、恢复了，有达标的方案但说不清是不是它的作用 / self_recovered 没人认领、也没有达标的方案就恢复了 /
	// not_needed 计划内的中断、没人认领（查询层补；没接处理流程时不给）
	OwnerStatus string `json:"ownerStatus,omitempty"`
	// PlanRecovery ownerStatus = plan_recovered / plan_unclear 时：几份方案达标、谁批准的（查询层补）；其余为 null
	PlanRecovery *IncidentPlanRecovery `json:"planRecovery"`
	// PlansToVerify 这起事件上几份方案的执行结果待核实（查询层补）；没有、没接上方案时为 0
	PlansToVerify int `json:"plansToVerify"`
	// WaitingSeconds 进行中、没人认领时：第一条通知发出去多久了（查询层补）；有人认领、已恢复或还没发出过通知为 null
	WaitingSeconds *int64 `json:"waitingSeconds"`

	// CoGroup 同一时刻一起出问题的那一组（同一条检测在几个对象上同时触发）；不在组里为 nil。
	// 只表示同时发生，不是因果上的源头（那是 Root）
	CoGroup *IncidentCoGroup `json:"coGroup"`

	// IncidentEpisodes 实际出问题的几段：最近一次（开始或复发）的时刻、各段相加的时长、几段（查询层按时间线补）
	IncidentEpisodes

	// Clearing 还在警告 / 事件中、但风险已降到清除门槛以下、正在等清除保持期（页面写「已回落，确认中」）；其余为 null。
	// 只在内存里的判断进度，状态本身不变；有它时出问题的时长只算到回落的那一刻
	Clearing *IncidentClearing `json:"clearing"`
	// EvidenceGaps 还没关闭的事件，这一轮它所依据、采集断了的几路（这一项证据不足、最后可信时间）：
	// 采集恢复前，开立、升级、回落与按删除收尾的判断都暂停在当前状态；没有为 null。只在内存里，主控重启后要等下一轮
	EvidenceGaps []EvidenceGap `json:"evidenceGaps"`
}

// IncidentExpected 一起计划内开的事件
type IncidentExpected struct {
	Kind  string `json:"kind"`  // rollout / window（ExpectedKind*）
	Label string `json:"label"` // 发布：工作负载名；维护时段：时段名
	// LabelHidden 维护时段的名字只给能管通知设置的人：看的人没有权限时 Label 为空串、这里为真
	LabelHidden bool `json:"labelHidden"`
	// WindowID 维护时段的编号（页面点过去看那一条用）：发布的、看的人没有权限看名字的为 null；那一条后来可能已经删掉
	WindowID *int64    `json:"windowId"`
	Until    time.Time `json:"until"`
	Ref      string    `json:"-"` // 来源自己认的编号，不对外
	// OverdueAt 转成正常故障的时刻；null = 没转过，仍按计划内
	OverdueAt *time.Time `json:"overdueAt"`
}

// IsExpected 现在按计划内的中断算（没转成正常故障）：不通知、不自动调查、不算进统计
func (inc *Incident) IsExpected() bool {
	return inc.Expected != nil && inc.Expected.OverdueAt == nil
}

// IncidentClearing 风险已回落、正在确认：从哪一刻降到门槛以下、保持到哪一刻没回升就进入恢复观察、出接口时还要等几秒
type IncidentClearing struct {
	Since            time.Time `json:"since"`
	ConfirmAt        time.Time `json:"confirmAt"`
	RemainingSeconds int64     `json:"remainingSeconds"`
}

// IncidentActualRecovery 服务实际恢复：主体对象再次就绪的时刻（快照里对象自己的就绪条件给的，落在这一轮异常期间才算）
type IncidentActualRecovery struct {
	At *time.Time `json:"at"` // 拿不到为 null（原因见 UnknownReason）
	// Basis 时刻从哪来：pod_ready（Pod 就绪）/ pods_ready（工作负载名下的 Pod 都就绪，取最后一个就绪的）/
	// probe_ok（探测开的事件：失败之后第一次打得开的那次探测）；拿不到为空串
	Basis string `json:"basis"`
	// UnknownReason 拿不到时为什么：no_ready_state（这类主体没有就绪状态可看：服务、入口、日志……）/
	// not_observed（有就绪状态，但没看到它在这一轮里重新就绪）/ lost（失联关闭，期间没有一直看着它）；拿到了为空串
	UnknownReason string `json:"unknownReason"`
	// RiskFellAt 风险回落的时刻（事件的时长算到这一刻）：拿不到服务恢复时页面改说这个；失联关闭的没有
	RiskFellAt *time.Time `json:"riskFellAt"`
}

// 服务恢复的时刻为什么拿不到
const (
	RecoveryUnknownNoReadyState = "no_ready_state"
	RecoveryUnknownNotObserved  = "not_observed"
	RecoveryUnknownLost         = "lost"
)

// 服务实际恢复的时刻从哪来
const (
	ActualRecoveryPodReady  = "pod_ready"
	ActualRecoveryPodsReady = "pods_ready"
	ActualRecoveryProbeOK   = "probe_ok" // 入口一类（探测开的）事件：失败之后第一次打得开的那次探测
)

// NewIncidentClearing 按回落时刻、确认到期的时刻与现在组装（还要等的秒数不小于 0）
func NewIncidentClearing(since, confirmAt, now time.Time) *IncidentClearing {
	return &IncidentClearing{Since: since, ConfirmAt: confirmAt, RemainingSeconds: max(0, int64(confirmAt.Sub(now).Seconds()))}
}

// IncidentCoGroup 同一时刻一起出问题的一组：同一个集群、同一条检测（同一项自带检测，或同一条告警条件）、
// 开立时间彼此相隔不超过 model.CoGroupWindowSeconds、至少 model.CoGroupMinIncidents 起（规则在 aiops/cogroup）。
// 一组只自动调查、自动起草复盘代表那一起，通知合成一条
type IncidentCoGroup struct {
	// ID 组编号 = 代表那一起的事件号（调查与复盘在它那里）
	ID string `json:"id"`
	// Representative 这一起是不是代表
	Representative bool `json:"representative"`
	// Size 组里一共几起（含代表）
	Size int `json:"size"`
	// Kind 哪一种组（model.CoGroupKind*）：simultaneous 同一时刻同一条检测一起触发；replicas 同一组副本先后出同样的事；
	// node 节点不就绪或重启时出的事；release 同一次发布带出的几起
	Kind string `json:"kind"`
	// Release kind = release 时：是哪一次发布（同步的应用与提交号）；其余为 nil
	Release *SyncedRelease `json:"release"`
	// WindowSeconds 开立时间相隔多久之内算一组（simultaneous = model.CoGroupWindowSeconds，replicas = model.ReplicaGroupWindowSeconds）
	WindowSeconds int `json:"windowSeconds"`
	// Members 组里各起（含代表，按开立先后）：详情总给；列表只在折叠视图、且这一起是代表时给，其余为空数组
	Members []IncidentLinkRef `json:"members"`
	// OpenedAt 组里各起开立的时刻（事件号 → 时刻；只在服务端用：调查结论之后又有几起加入）
	OpenedAt map[string]time.Time `json:"-"`
}

// IncidentCoGroupMember 一起事件归进了某一组（发给订阅者：通知模块据此把一组的通知合成一条）。
// 启动时把库里没关闭的组员逐条再发一次
type IncidentCoGroupMember struct {
	ClusterID  string
	IncidentID string
	GroupID    string // 代表的事件号
	Subject    string
	// Rule 哪条检测：detector:<项> / condition:<编号>（cogroup.RuleOf）
	Rule string
	// Closed 这个组员的事件关闭了（只带 ClusterID、IncidentID、GroupID）：组的关系不再变，订阅者可以不再记着它
	Closed bool
	// Restored 启动时从库里放回的（不是这一刻新加入的）
	Restored bool
}

// CoGroupHold 一起事件的自动调查等到什么时候再定（Until 为零 = 不用等），以及它在不在组里、是不是代表、是哪一种组
type CoGroupHold struct {
	Until          time.Time
	GroupID        string
	Representative bool
	Kind           string // model.CoGroupKind*；不在组里为空串
}

// SyncedRelease 一次由同步带来、带提交号的发布（同一次发布带出的几起按它归组）
type SyncedRelease struct {
	Origin   string `json:"origin"`   // 谁做的（变更的来源码，现在只有 argocd）
	App      string `json:"app"`      // 同步的应用
	Revision string `json:"revision"` // 提交号（前 7 位）
}

// IncidentEpisodes 事件实际出问题的情况：开始与每次复发各起一段，进入恢复观察止一段
type IncidentEpisodes struct {
	// LastActiveAt 最近一次出问题的时刻：最后一次复发，没复发过为开始时刻（列表默认按它排）
	LastActiveAt time.Time `json:"lastActiveAt"`
	// ActiveSeconds 各段出问题的时长相加（不含两段之间已恢复的时间）；还在异常中的那段算到现在。EndUnknown 时为 0（不给数）
	ActiveSeconds int64 `json:"activeSeconds"`
	// EndUnknown 因失联关闭（ClosedLost）：关闭时刻不是异常结束的时刻，不知道何时结束，出问题的时长不给数
	EndUnknown bool `json:"endUnknown"`
	// Episodes 几段（= 复发次数 + 1）
	Episodes int `json:"episodes"`
	// RoundStartedAt 这一轮的起点：从最后一段往前，与上一段的恢复相隔不到 model.IncidentRecurWithinSeconds 的几段算同一轮
	// （incident.RoundStart）；没复发过为开始时刻。判断「什么时候开始、哪些变更在它之前」按它
	RoundStartedAt time.Time `json:"roundStartedAt"`
	// RoundFirstEpisode 这一轮从第几段起（从 1 算，到最后一段为止）；没复发过为 1
	RoundFirstEpisode int `json:"roundFirstEpisode"`
}

// BeforeRound t（如一份调查结论的时刻）早于这一轮的起点：是上一轮的事，不能拿来解释这一轮。这一轮的起点不知道时为 false
func (e IncidentEpisodes) BeforeRound(t time.Time) bool {
	return !e.RoundStartedAt.IsZero() && t.Before(e.RoundStartedAt)
}

// IncidentSegment 事件出问题的一段：从什么时候开始、什么时候进入恢复观察（还在异常中为 nil）
type IncidentSegment struct {
	StartedAt time.Time
	EndedAt   *time.Time
	// RecoveredAt 这一段之后进入恢复观察的时刻（状态机判「再出问题算不算同一起」从这一刻量）；没记下为 nil。
	// EndedAt 是异常结束（风险回落）的时刻，早于它一个确认期
	RecoveredAt *time.Time
}

// 处理人一栏的状态（Incident.OwnerStatus）
const (
	OwnerClaimed = "claimed"
	// OwnerAwaiting 转交给了某人、对方还没点「我来处理」（已指派，等待接手）
	OwnerAwaiting      = "awaiting"
	OwnerUnclaimed     = "unclaimed"
	OwnerPlanRecovered = "plan_recovered"
	// OwnerPlanUnclear 没人认领、恢复了，有达标的方案，但不知道改动执行没有、或执行完之前就已经恢复：说不清是不是它的作用
	OwnerPlanUnclear   = "plan_unclear"
	OwnerSelfRecovered = "self_recovered"
	// OwnerLostClosed 没人认领、因失联关闭（ClosedLost）：关闭不等于恢复，不说自己恢复的
	OwnerLostClosed = "lost_closed"
	// OwnerNotNeeded 计划内的中断、没人认领：不需要认领（转成正常故障后照平时的规则）
	OwnerNotNeeded = "not_needed"
)

// IncidentPlanRecovery 没人认领、按方案恢复的事件：达标的方案几份、哪些人批准的（按批准先后去重）、有没有 AtlHyper 按白名单自己执行的
type IncidentPlanRecovery struct {
	Plans      int      `json:"plans"`
	ApprovedBy []string `json:"approvedBy"`
	Auto       bool     `json:"auto"`
	// Unclear 达标的方案里几份说不清是不是它让事件恢复的（Plans 里已含；plan_unclear 时全部都是）
	Unclear int `json:"unclear"`
}

// IncidentOwner 事件的处理人
type IncidentOwner struct {
	UserID int64  `json:"userId"`
	Name   string `json:"name"`
	// ClaimedAt 认领 / 接手的时刻；Awaiting 时为转交的时刻
	ClaimedAt time.Time `json:"claimedAt"`
	// Awaiting 已指派给这个人（别人转交的）、对方还没点「我来处理」：还不算有人接手（页面写「已指派给某人，等待接手」）
	Awaiting bool `json:"awaiting"`
	// Mine 处理人是不是这次请求的人（网关按请求填，不存库）
	Mine bool `json:"mine"`
}

// 被连带对象的证据来源（IncidentAffected.Source、IncidentDetail.ImpactsUnchecked）
const (
	ImpactSourceCallerEdge = "caller_edge" // 调用一侧的边：它调成员（或路径上的服务）失败
	ImpactSourceIngressSLO = "ingress_slo" // 入口的请求统计：5xx
	ImpactSourceProbe      = "probe"       // 外部探测：连续失败
)

// ImpactSources 全部证据来源（排序）
var ImpactSources = []string{ImpactSourceCallerEdge, ImpactSourceIngressSLO, ImpactSourceProbe}

// ImpactRoundEvaluated 一起事件算过被连带对象（哪一类证据都没取到也记），与证据类别记在同一处：
// 有它而一类证据都没取到 = 没取到调用数据；连它都没有 = 没算过（改版前就结束的事件）
const ImpactRoundEvaluated = "evaluated"

// IncidentImpactsMax 每起事件最多记几个被连带的对象（与记下的 K8s 事件同一个量级）：到上限后不再新增（已有的照常更新），
// 并记一条 ImpactRoundCapped，详情据此写「只记了前 N 个」
const IncidentImpactsMax = IncidentK8sEventsMax

// ImpactRoundCapped 一起事件的被连带对象到了上限、有新对象没记上（与证据类别记在同一处）
const ImpactRoundCapped = "capped"

// 被连带一栏的情况（IncidentDetail.ImpactsStatus）
const (
	ImpactsStatusOK          = "ok"
	ImpactsStatusNoData      = "no_data"
	ImpactsStatusUnderRoot   = "under_root"
	ImpactsStatusNotRecorded = "not_recorded"
)

// IncidentAffected 被一起事件连带、自己没开事件的对象：不是事件，不单独发通知，只作为源头的影响范围出现
type IncidentAffected struct {
	EntityKey string `json:"entityKey"`
	Kind      string `json:"kind"` // service / ingress / external
	// Name、Environment 显示用（EntityLabel）：读出时按 EntityKey 填
	Name        string `json:"name"`
	Environment string `json:"environment"`
	// Via 经它连带上的那个对象（成员或路径上的上一个对象，实体键）；Edge 那一步的边：calls / routes_to / serves
	Via string `json:"via"`
	// ViaName、ViaEnvironment Via 显示用的名字与环境（EntityLabel）
	ViaName        string    `json:"viaName"`
	ViaEnvironment string    `json:"viaEnvironment"`
	Edge           string    `json:"edge"`
	FirstSeen      time.Time `json:"firstSeen"`
	LastSeen       time.Time `json:"lastSeen"`
	// FailedCalls 各轮里最大的失败次数：服务 = 调它失败的次数（最近 15 分钟），入口 = 5xx 次数（最近 5 分钟），域名 = 连续失败次数
	FailedCalls int64 `json:"failedCalls"`
	// PeakErrorPct 各轮里最高的错误率（百分数）；域名为 nil
	PeakErrorPct *float64 `json:"peakErrorPct"`
	Source       string   `json:"source"` // ImpactSource*
}

// IncidentAffectedUpdate 一起事件的被连带对象变了（发给通知：源头那条的影响范围写上）；EntityKeys 是这起事件进行期间记下的全部
type IncidentAffectedUpdate struct {
	ClusterID  string
	IncidentID string
	EntityKeys []string
}

// IncidentLinkRef 关联另一端的事件摘要
type IncidentLinkRef struct {
	IncidentID       string         `json:"incidentId"`
	Subject          string         `json:"subject"`
	SubjectType      string         `json:"subjectType"`
	SubjectNamespace string         `json:"subjectNamespace"`
	SubjectName      string         `json:"subjectName"`
	State            EntityState    `json:"state"`
	Severity         string         `json:"severity"`
	Path             []LinkPathStep `json:"path,omitempty"`     // 详情里给：从受影响事件走到源头的依赖路径
	LinkedAt         *time.Time     `json:"linkedAt,omitempty"` // 详情里给
	// StartedAt、RootCause 那一起的开始与根因实体（故障链画受影响 / 源头那一行用；不进接口）
	StartedAt time.Time `json:"-"`
	RootCause string    `json:"-"`
	// Onset 那一起的根因实体的信号开始变坏的时刻（与故障链上源头一环同一种时刻；查询层补，取不到为零值，不进接口）
	Onset time.Time `json:"-"`
}

// IncidentEntity 受影响实体
type IncidentEntity struct {
	IncidentID string  `json:"incidentId"`
	EntityKey  string  `json:"entityKey"`
	EntityType string  `json:"entityType"`
	Namespace  string  `json:"namespace"` // 由 EntityKey 解析；集群级对象为空串
	Name       string  `json:"name"`      // 由 EntityKey 解析
	RLocal     float64 `json:"rLocal"`
	RFinal     float64 `json:"rFinal"`
	Role       string  `json:"role"`
}

// IncidentTimeline 事件时间线条目
type IncidentTimeline struct {
	ID         int64     `json:"id"`
	IncidentID string    `json:"incidentId"`
	Timestamp  time.Time `json:"timestamp"`
	EventType  string    `json:"eventType"`
	EntityKey  string    `json:"entityKey"`
	Detail     string    `json:"detail"`
}

// 时间线事件类型常量
const (
	TimelineAnomalyDetected     = "anomaly_detected"
	TimelineStateChange         = "state_change"
	TimelineMetricSpike         = "metric_spike"
	TimelineRootCauseIdentified = "root_cause_identified"
	TimelineRecoveryStarted     = "recovery_started"
	// TimelineRiskCleared 这一段异常结束：风险降到清除门槛以下、之后一直保持到进入恢复观察的那一刻（进入恢复观察时补记，
	// 时刻早于同时写的 recovery_started；之前的版本没有这一条，异常结束按 recovery_started 算）。展示条目的种类与它同名
	TimelineRiskCleared    = "risk_cleared"
	TimelineRecurrence     = "recurrence"
	TimelineSeverityRaised = "severity_raised"
	// TimelineSeverityCapped 严重度被封顶（风险已到更高一档）；Detail 为 SeverityCap 的 JSON，每起事件一条。展示条目的种类与它同名
	TimelineSeverityCapped = "severity_capped"
	// 处理流程（A3）：Detail 是 OwnerChangeDetail 的 JSON
	TimelineClaimed   = "claimed"
	TimelineHandedOff = "handed_off"
	TimelineReleased  = "released"
	// TimelineConditionMatched 告警条件并入；Detail 为 ConditionMatchDetail 的 JSON
	TimelineConditionMatched = "condition_matched"
	// 方案的几步（方案模块写；实体键是改动的对象，Detail 是 PlanStepDetail 的 JSON）
	TimelinePlanApproved       = "plan_approved"        // 批准并开始执行（AtlHyper 按白名单自己执行的，批准人为 atlhyper）
	TimelinePlanExecuted       = "plan_executed"        // 执行完成，开始观察
	TimelinePlanSucceeded      = "plan_succeeded"       // 观察期满，达标，改动保留
	TimelinePlanFailed         = "plan_failed"          // 失败（下发失败、对象不在、没法判或没达标又改不回去；原因在说明代码）
	TimelinePlanRolledBack     = "plan_rolled_back"     // 没达标，已改回原值
	TimelinePlanRollbackFailed = "plan_rollback_failed" // 没达标，改回原值也失败了
	// 改回去之后再盯一段的结果（没法判的原因在说明代码）
	TimelinePlanRollbackRecovered    = "plan_rollback_recovered"
	TimelinePlanRollbackNotRecovered = "plan_rollback_not_recovered"
	TimelinePlanRollbackUnjudged     = "plan_rollback_unjudged"
	// TimelinePlanWithdrawn 批准之后、指令被 Agent 取走之前撤掉了（谁撤的在 Detail 的 actor，为什么在说明代码）
	TimelinePlanWithdrawn = "plan_withdrawn"
	// TimelinePlanReceipt 方案下结论之后才到的执行回执（成没成、与结论反不反在说明代码 late_* / conflicting_receipts）
	TimelinePlanReceipt = "plan_receipt"
	// TimelinePlanVerified 有人核实了待核实的方案：实际生效了没有在说明代码 verified_*，谁核实的在 actor，写的那句话在 note
	TimelinePlanVerified = "plan_verified"
	// TimelinePlanRecoveredAfterTaken 批准之后事件已经恢复，但指令当时已被 Agent 取走，照做
	TimelinePlanRecoveredAfterTaken = "plan_recovered_after_taken"
	TimelinePlanAutoHeld            = "plan_auto_held" // 白名单里的方案没有自动执行：原因在说明代码（model.PlanHeld*）；自动执行要的几项没齐时没有代码，缺的几项在 Detail 的 gaps
	// TimelineInvestigationSkipped 没有（重新）自动调查：距上次太近、24 小时内次数够了、归成一组只查代表、调用前额度已用完、主体在测试工具名单里；
	// Detail 为 InvestigationSkip 的 JSON。展示条目的种类与它同名
	TimelineInvestigationSkipped = "investigation_skipped"
	// TimelineFollowedBy 恢复后稳定够久又出问题，另开了一起，这一起到此结束（关闭，原因为已恢复）；
	// Detail 为 FollowedByDetail 的 JSON。展示条目的种类与它同名
	TimelineFollowedBy = "followed_by"
	// TimelineExpectedOverdue 计划内的中断转成正常故障；Detail 为 ExpectedOverdueDetail 的 JSON。展示条目的种类与它同名
	TimelineExpectedOverdue = "expected_overdue"
)

// ExpectedOverdueDetail 转成正常故障那一条：原来算哪一种计划内（ExpectedKind*）、叫什么、为什么转（Overdue*）
type ExpectedOverdueDetail struct {
	Kind   string `json:"kind"`
	Label  string `json:"label"`
	Reason string `json:"reason"`
	// LabelHidden 看的人没有通知设置的权限，维护时段的名字不给（Label 为空串）；只在出接口时标，不落库
	LabelHidden bool `json:"labelHidden,omitempty"`
}

// FollowedByDetail 另开了一起那一条：后一起的编号、从恢复到后一起开始稳定了多久、当时「多久之内算同一起」的门槛
type FollowedByDetail struct {
	NextIncidentID     string `json:"nextIncidentId"`
	StableSeconds      int64  `json:"stableSeconds"`
	RecurWithinSeconds int    `json:"recurWithinSeconds"`
}

// IncidentNeighbor 同一对象前后相接的另一起（恢复后稳定够久又出问题另开的）：编号与起止
type IncidentNeighbor struct {
	ID        string     `json:"id"`
	StartedAt time.Time  `json:"startedAt"`
	EndedAt   *time.Time `json:"endedAt"` // 异常结束（最后一次进入恢复观察）的时刻；还在异常中为 null
	// GapSeconds 两起之间稳定了多久：前一起恢复 → 后一起开始（前一起没记下恢复时刻时为 null）
	GapSeconds *int64 `json:"gapSeconds"`
}

// 复发时没有重新自动调查的原因（InvestigationSkip.Reason）
const (
	InvestigationSkipInterval = "interval"  // 距上次自动调查不到 AfterSeconds
	InvestigationSkipDailyCap = "daily_cap" // 24 小时内已自动调查 PerDay 次
	// InvestigationSkipGrouped 这一起与同一条检测同一时刻触发的另外几起归成了一组，只自动调查代表那一起（GroupIncidentID）
	InvestigationSkipGrouped = "grouped"
	// InvestigationSkipBudget 调用前额度已用完（后台分析的，或后台分析做完后深度分析的），没有调用；用完的是哪一项在 Budget。
	// 同一起事件、同一个用途只记一次
	InvestigationSkipBudget = "budget"
	// InvestigationSkipTestTool 这起事件的主体在测试工具名单的命名空间里：照常检测、照常开事件，但不自动调查（人可以手动调查）
	InvestigationSkipTestTool = "test_tool"
	// InvestigationSkipSameTrigger 同一起事件、同一种触发（开立 / 升级，在 Trigger）不久前刚自动调查过（LastAt，间隔 AfterSeconds 内），
	// 这次不重复查。同一起、同一种触发在一个间隔里只记一条
	InvestigationSkipSameTrigger = "same_trigger"
	// InvestigationSkipLinked 这一起按依赖路径归到了源头（RootIncidentID）下：调查与复盘见源头，不另外自动调查（人可以手动调查）
	InvestigationSkipLinked = "linked"
	// InvestigationSkipWeakSignal 开立时只有一个弱信号（低流量服务的一次失败这一类）：开立时不自动调查，升级时照常查（人可以手动调查）
	InvestigationSkipWeakSignal = "weak_signal"
	// InvestigationSkipQuickRecovery 自动深度分析先等了 WaitSeconds，到时风险已回落、累计异常 ActiveSeconds 不到 LimitSeconds
	// （很快自己恢复）：没有自动做深度分析（摘要照常；人可以手动深入调查）
	InvestigationSkipQuickRecovery = "quick_recovery"
	// InvestigationSkipExpected 这一起是计划内的中断：不自动调查，转成正常故障后照平时的规则（人可以手动调查）
	InvestigationSkipExpected = "expected"
	// InvestigationSkipFreshConclusion 上一份深度分析（LastAt，把握 ConfidencePct）还新、之后没有新的信号种类、新的受影响对象与新的变更：
	// 这次触发（Trigger）沿用它，没有再自动做一遍深度分析（摘要照常；人可以手动深入调查）。同一起、同一种触发只记一条
	InvestigationSkipFreshConclusion = "fresh_conclusion"
	// InvestigationSkipQueue* 自动深度分析排过队（同时查的起数有上限），轮到时已不该查，没有开始、没有调模型（人可以手动深入调查）：
	// AutoOff 档位已是「只看」（或读不到档位）；NotDue 自动触发的条件已不满足（改成手动、不在定时窗口、门槛改高或关了、读不到设置）；Closed 事件已关闭
	InvestigationSkipQueueAutoOff = "queue_auto_off"
	InvestigationSkipQueueNotDue  = "queue_not_due"
	InvestigationSkipQueueClosed  = "queue_closed"
)

// InvestigationSkip 复发时没有重新自动调查那一条：为什么、上次自动调查在几点、当时的间隔与上限（结构化，读回时不解析文字）
type InvestigationSkip struct {
	Reason string    `json:"reason"`
	LastAt time.Time `json:"lastAt"` // 上次自动调查的时刻
	Runs   int       `json:"runs"`   // 24 小时内已自动调查几次
	// AfterSeconds / PerDay 当时的间隔与上限（之后改了参数，记录照旧读得通）
	AfterSeconds int `json:"afterSeconds"`
	PerDay       int `json:"perDay"`
	// Scope 次数按什么算：空 = 这一起事件；subject = 同一个对象、同一条检测（跨事件算，新开的一起用）
	Scope string `json:"scope,omitempty"`
	// GroupIncidentID / GroupSize reason = grouped：调查在哪一起（组的代表）、组里一共几起
	GroupIncidentID string `json:"groupIncidentId,omitempty"`
	GroupSize       int    `json:"groupSize,omitempty"`
	// GroupKind reason = grouped：哪一种组（model.CoGroupKind*）；旧记录没有，按同一时刻那一种写
	GroupKind string `json:"groupKind,omitempty"`
	// Budget reason = budget：哪个用途、每天还是每月、哪一项用完、什么时候恢复
	Budget *budget.Exhaustion `json:"budget,omitempty"`
	// ConfidencePct / LastTokens reason = fresh_conclusion：沿用的那份结论对根因的把握（百分数）、那一次用了多少 token（输入 + 输出）
	ConfidencePct int `json:"confidencePct,omitempty"`
	LastTokens    int `json:"lastTokens,omitempty"`
	// Trigger reason = same_trigger / fresh_conclusion：被挡下的是哪一种触发（incident_created / state_escalated / severity_raised）
	Trigger string `json:"trigger,omitempty"`
	// RootIncidentID reason = linked：归到的源头（调查与复盘在它那里）
	RootIncidentID string `json:"rootIncidentId,omitempty"`
	// WaitSeconds / LimitSeconds / ActiveSeconds reason = quick_recovery：开立后等了多久、累计异常不到多少算很快、到时的累计异常（秒）
	WaitSeconds   int   `json:"waitSeconds,omitempty"`
	LimitSeconds  int   `json:"limitSeconds,omitempty"`
	ActiveSeconds int64 `json:"activeSeconds,omitempty"`
}

// InvestigationScopeSubject 每天上限按同一个对象、同一条检测算（跨事件）
const InvestigationScopeSubject = "subject"

// TimelinePlanKinds 方案那几种时间线类型（展示条目的种类与它同名）
var TimelinePlanKinds = []string{
	TimelinePlanApproved, TimelinePlanExecuted, TimelinePlanSucceeded, TimelinePlanFailed, TimelinePlanRolledBack, TimelinePlanRollbackFailed,
	TimelinePlanRollbackRecovered, TimelinePlanRollbackNotRecovered, TimelinePlanRollbackUnjudged,
	TimelinePlanWithdrawn, TimelinePlanRecoveredAfterTaken, TimelinePlanReceipt, TimelinePlanVerified, TimelinePlanAutoHeld,
}

// PlanStepDetail 方案那几条时间线的内容（结构化，读回时不解析文字）
type PlanStepDetail struct {
	PlanID string `json:"planId"`
	Change string `json:"change"`          // 改动类型（scale / update_image / restart / set_resources / rollback_image）
	Actor  string `json:"actor,omitempty"` // plan_approved：谁批准的（atlhyper = AtlHyper 按白名单自己执行）；plan_withdrawn：谁撤回的（atlhyper = 理由不成立了自己撤的）；plan_verified：谁核实的
	Code   string `json:"code,omitempty"`  // 结果的说明代码（如 criteria_met、command_failed）；没有为空
	// Gaps plan_approved：批准那一刻缺的几项（自动执行要的几项；空数组 = 都齐，改版前的为 null）；plan_auto_held：缺的几项
	Gaps []PlanNeedGap `json:"gaps,omitempty"`
	// Note plan_verified：核实的人写的那句话
	Note string `json:"note,omitempty"`
	// TakenOver plan_failed：对象被谁接管了、所以停下；没有为 nil
	TakenOver *PlanTakenOver `json:"takenOver,omitempty"`
	// Execution 这一步说的那条指令执行没有、凭什么知道的（model.PlanExec*；已改回、改回失败说的是改回去那条）；改版前的没有
	Execution string `json:"execution,omitempty"`
}

// PlanTakenOver 方案的对象被谁、在什么时候接管了
type PlanTakenOver struct {
	Kind string `json:"kind"` // model.PlanTakenBy*
	By   string `json:"by"`   // 谁：客户端名、指令号、HPA 或 Argo 应用名；对象被重建的为空串
	At   string `json:"at"`   // 什么时候（RFC 3339，UTC）；不知道（HPA、Argo）为空串，按那一步的时刻说「发现」
}

// PlanNeedGap 方案执行前缺的一项（Need 取 model.PlanNeed* 之一）
type PlanNeedGap struct {
	Need string `json:"need"`
	// Unverified 核对不了（读不到、读库出错）：按缺算
	Unverified bool `json:"unverified"`
}

// 事件的关闭原因（aiops_incidents.close_reason）；未关闭为空串
const (
	CloseReasonRecovered = "recovered" // 恢复观察期满
	CloseReasonStale     = "stale"     // 失联：主体长时间没有被评估（对象已删除或 Agent 断连）
)

// IncidentDetail 事件详情（API 响应）
type IncidentDetail struct {
	Incident
	Entities []*IncidentEntity   `json:"entities"`
	Timeline []*IncidentTimeline `json:"timeline"`

	// ActualRecovery 服务实际恢复（查询层按当前快照补）：风险已回落（确认中、恢复观察中或已关闭）时给；还在异常中为 null
	ActualRecovery *IncidentActualRecovery `json:"actualRecovery"`

	// 以下为详情页的展示形态。
	// Headline / Evidence / TimelineView 由事件存储按库里的记录算出；Impact / Members 由查询层按当前快照补上
	Headline *IncidentHeadline `json:"headline"` // nil = 没有证据（原因见 EvidenceStatus）
	// EvidenceStatus 证据的情况：recorded = 有证据；propagation_only = 只有依赖传播、本主体没有本地异常；
	// not_recorded = 改版前的事件，当时没有记录证据
	EvidenceStatus string `json:"evidenceStatus"`
	// SubjectPresent 主体的对象在当前快照里是否还在（已删除时「下一步」里的查看按钮不可用）；nil = 不知道（快照不可用或类型不在快照里）
	SubjectPresent *bool                  `json:"subjectPresent"`
	Impact         IncidentImpact         `json:"impact"`       // 始终是对象：各项为 nil = 不知道或不适用（如集群快照不可用）
	Evidence       []IncidentEvidence     `json:"evidence"`     // 按信号类型去重，最高分从高到低
	Members        []IncidentMember       `json:"members"`      // 与 Entities 一一对应，带当前快照里的状态
	TimelineView   []IncidentTimelineItem `json:"timelineView"` // 状态与严重度的变化 + 合并后的检测记录
	// Verdict 顶上那句结论用哪个模板、填什么（查询层按证据与影响数字算好，页面只取模板）
	Verdict IncidentVerdict `json:"verdict"`
	// RootNote 组员页顶上那一行：归到了哪个源头下、按两起现在的状态取哪种说法（查询层补；没有归到过源头下为 nil）
	RootNote *IncidentRootNote `json:"rootNote"`
	// Similar 同一主体在这起之前出过的事件（查询层补；查不到为 nil）
	Similar *IncidentSimilar `json:"similar"`
	// Previous / Next 恢复后稳定够久又出问题时前后另开的那一起（这一起接在谁后面 / 后面另开了谁）；没有为 null
	Previous *IncidentNeighbor `json:"previous"`
	Next     *IncidentNeighbor `json:"next"`
	// Segments 各段的起止（从早到晚；故障链按这一轮画、写出各段，不出详情接口）
	Segments []IncidentSegment `json:"-"`
	// RecurRule 这起事件恢复后再出问题算不算同一起（RecurRuleReopen / RecurRuleSame，Incident.RecurRule）；
	// RecurWithinSeconds 另开的门槛（model.IncidentRecurWithinSeconds），页面据此写说明
	RecurRule          string `json:"recurRule"`
	RecurWithinSeconds int    `json:"recurWithinSeconds"`
	// Observation 恢复观察中：观察期多长、预计何时关闭（ObservationOf）；不在恢复观察中为 null
	Observation *IncidentObservation `json:"observation"`
	// Impacts 被这一起连带、自己没开事件的对象（调用它失败的服务、5xx 的入口、探测失败的域名；记在源头或没有归到别人下面的那一起下，按首次先后）
	Impacts []IncidentAffected `json:"impacts"`
	// ImpactsStatus 被连带一栏的情况：ok = 进行期间取到过证据（Impacts 为空就是没有被连带的）；
	// no_data = 算过、一类证据都没取到过（没取到调用数据，不是没有）；under_root = 归到了源头下、自己没有记录（被连带的对象记在源头那一起）；
	// not_recorded = 没算过（改版前就结束的事件）
	ImpactsStatus string `json:"impactsStatus"`
	// ImpactsUnchecked 进行期间一次都没取到的证据类别（ImpactSource*，排序）：那几类的对象可能没记上
	ImpactsUnchecked []string `json:"impactsUnchecked"`
	// ImpactsLimit 被连带对象到了上限、有新对象没记上时为上限 N（页面写「只记了前 N 个」）；没到上限为 nil
	ImpactsLimit *int `json:"impactsLimit"`
	// ExpectedRelease 计划内的发布背后的那次发布（查询层按变更记录补）；不是发布、没查到为 null
	ExpectedRelease *IncidentRelease `json:"expectedRelease"`
	// Moments 来龙去脉的几个时刻（MomentsOf，查询层补）
	Moments []IncidentMoment `json:"moments"`
	// InvestigationState 原因查到哪一步（model.InvestigationState*，查询层补）：只说查没查清，谁都能看；结论本身另有权限
	InvestigationState string `json:"investigationState"`
}

// 证据的情况（IncidentDetail.EvidenceStatus）
const (
	EvidenceRecorded        = "recorded"
	EvidencePropagationOnly = "propagation_only"
	EvidenceNotRecorded     = "not_recorded"
)

// 证据的信号类型（由指标名归类）
const (
	SignalContainerCrash      = "container_crash"
	SignalWorkloadUnavailable = "workload_unavailable"
	SignalK8sEvent            = "k8s_event"
	SignalRestarts            = "restarts"
	SignalNotReady            = "not_ready"
	SignalResource            = "resource"
	SignalNodePressure        = "node_pressure"
	SignalAPMErrors           = "apm_errors"
	SignalAPMLatency          = "apm_latency"
	SignalLogErrors           = "log_errors"
	// SignalAlertCondition 用户设的告警条件过线（证据按指标分行，Reason 为指标键，如 pod.memory_limit_pct）
	SignalAlertCondition = "alert_condition"
	// SignalRuntime 服务自己上报的运行时异常（协程、堆、连接池占满）
	SignalRuntime = "runtime"
	// SignalJobFailed Job 判定失败（Reason 为 K8s 的失败原因，如 BackoffLimitExceeded）
	SignalJobFailed = "job_failed"
	// SignalNodeDown 节点不就绪或重启过（主体是节点的那一起；Reason 为 not_ready / rebooted）
	SignalNodeDown = "node_down"
	SignalOther    = "other"
)

// MetricNodeDown 节点不就绪或重启的证据用的指标名（aiops/nodedown 写，归到 SignalNodeDown）
const MetricNodeDown = "node_down"

// IncidentHeadline 结论那一句话的素材：主证据（分数最高的一条）
type IncidentHeadline struct {
	Signal          string `json:"signal"`
	Reason          string `json:"reason"` // 原因码 / 取值；没有时为空串
	AffectedMembers int    `json:"affectedMembers"`
	TotalMembers    int    `json:"totalMembers"`
	// UnavailablePercent 主证据是「原因」类信号（容器崩溃 / 未就绪 / 重启）且同时有工作负载不可用时，带上不可用比例，
	// 结论写成「N 个 Pod …，工作负载不可用 X%」；否则 nil
	UnavailablePercent *int `json:"unavailablePercent"`
}

// IncidentImpact 影响数字；不适用的项为 nil
type IncidentImpact struct {
	DesiredReplicas   *int `json:"desiredReplicas"`   // 只对 Deployment / StatefulSet / DaemonSet 主体
	AvailableReplicas *int `json:"availableReplicas"` // 同上
	// RestartedPods / RestartsTotal 上一次重启在近 RestartWindowSeconds 内（或时刻不知道）的成员 Pod 几个、它们累计重启几次
	// （与总览简报同一条规则 cluster.Pod.RecentRestart）；没有这样的成员 Pod 时都为 nil（不写这一句）
	RestartedPods        *int `json:"restartedPods"`
	RestartsTotal        *int `json:"restartsTotal"`
	RestartWindowSeconds int  `json:"restartWindowSeconds"`
}

// IncidentImpactForModel 影响数字交给模型的写法：重启次数是这些 Pod 起来以来的总数（窗口内重启了几次没有这个数），
// 字段名与那一句都照这个意思写，免得读成窗口内的次数
type IncidentImpactForModel struct {
	DesiredReplicas       *int   `json:"desiredReplicas"`
	AvailableReplicas     *int   `json:"availableReplicas"`
	RestartedPods         *int   `json:"restartedPods,omitempty"`
	RestartsSincePodStart *int   `json:"restartsSincePodStart,omitempty"`
	RestartWindowSeconds  int    `json:"restartWindowSeconds"`
	Restarts              string `json:"restarts,omitempty"` // 「近 N 小时内重启过的成员 Pod M 个（这些 Pod 起来以来共重启 K 次）」
}

// ForModel 见 IncidentImpactForModel
func (i IncidentImpact) ForModel() IncidentImpactForModel {
	out := IncidentImpactForModel{DesiredReplicas: i.DesiredReplicas, AvailableReplicas: i.AvailableReplicas, RestartWindowSeconds: i.RestartWindowSeconds}
	if i.RestartedPods != nil && i.RestartsTotal != nil {
		out.RestartedPods, out.RestartsSincePodStart = i.RestartedPods, i.RestartsTotal
		hours := int(math.Round(float64(i.RestartWindowSeconds) / 3600))
		out.Restarts = fmt.Sprintf("近 %d 小时内重启过的成员 Pod %d 个（这些 Pod 起来以来共重启 %d 次）", hours, *i.RestartedPods, *i.RestartsTotal)
	}
	return out
}

// IncidentEvidence 一类信号的证据
type IncidentEvidence struct {
	Signal          string `json:"signal"`
	Reason          string `json:"reason"`
	AffectedMembers int    `json:"affectedMembers"`
	Detail          string `json:"detail"` // 最近一次的原文（已去掉 Pod UID 等噪音）
	// ModelDetail 最近一次交给模型的原文（同样去掉噪音）；没有单独写法为空，ForModel 退回 Detail
	ModelDetail string    `json:"-"`
	FirstSeen   time.Time `json:"firstSeen"`
	LastSeen    time.Time `json:"lastSeen"`
	Hits        int       `json:"hits"`
	MaxScore    float64   `json:"maxScore"`
}

// ForModel 这条证据交给模型的形态：原因码经 ReasonForModel，原文取给模型的那一句
func (e IncidentEvidence) ForModel() IncidentEvidence {
	e.Reason = ReasonForModel(e.Signal, e.Reason)
	e.Detail, e.ModelDetail = orDetail(e.ModelDetail, e.Detail), ""
	return e
}

// ForModel 主证据交给模型的形态：原因码经 ReasonForModel
func (h IncidentHeadline) ForModel() IncidentHeadline {
	h.Reason = ReasonForModel(h.Signal, h.Reason)
	return h
}

// IncidentMember 成员实体 + 当前快照里的状态
type IncidentMember struct {
	EntityKey  string  `json:"entityKey"`
	EntityType string  `json:"entityType"`
	Namespace  string  `json:"namespace"`
	Name       string  `json:"name"`
	Role       string  `json:"role"`
	RFinal     float64 `json:"rFinal"`  // 0–100
	IsLead     bool    `json:"isLead"`  // 源头：事件的根因实体；另有成员开始出问题更早时取最早的（与故障链的源头同一个判断）
	Present    bool    `json:"present"` // 当前快照里还在；false 时以下三项为空
	Status     string  `json:"status"`  // K8s 的叫法（Pod 为 DisplayStatus，正在被删除时是 Terminating）
	// StatusTone 状态的配色分组：ok / pending / bad；不在快照里为空串
	StatusTone string `json:"statusTone"`
	Restarts   *int   `json:"restarts"`
	Ready      string `json:"ready"`
	// CreatedAt Pod 的创建时刻（UTC）；不是 Pod、已不在快照里、或创建时刻不知道时为 nil
	CreatedAt *time.Time `json:"createdAt"`
	// CreatedAfterStart Pod 在事件开始之后才建（被删掉重建过）：Restarts 只从重建算起，之前的重启看不到
	CreatedAfterStart bool `json:"createdAfterStart"`
	// Host 入口：经过它的对外域名（有几个时取字母序第一个）；按 K8s Ingress 名记的入口、或对不上域名时为空
	Host string `json:"host,omitempty"`
}

// 时间线展示条目的种类
const (
	TimelineItemCreated          = "created"
	TimelineItemEscalated        = "escalated"
	TimelineItemSeverityRaised   = "severity_raised"
	TimelineItemRecoveryStarted  = "recovery_started"
	TimelineItemRiskCleared      = TimelineRiskCleared
	TimelineItemRecurred         = "recurred"
	TimelineItemClosed           = "closed"
	TimelineItemClosedStale      = "closed_stale"
	TimelineItemAnomaly          = "anomaly" // 合并后的检测记录
	TimelineItemNote             = "note"    // 其余（旧版本写下的类型），原文放在 Detail
	TimelineItemClaimed          = "claimed"
	TimelineItemAccepted         = "accepted" // 转交给自己的那一起点了「我来处理」（接手）
	TimelineItemHandedOff        = "handed_off"
	TimelineItemReleased         = "released"
	TimelineItemConditionMatched = "condition_matched"
	TimelineItemFollowedBy       = TimelineFollowedBy
	// TimelineItemInvestigationSkipped 复发了、但没有重新自动调查（内容在 Skip）
	TimelineItemInvestigationSkipped = TimelineInvestigationSkipped
	// TimelineItemSeverityCapped 严重度被封顶（内容在 Cap）
	TimelineItemSeverityCapped = TimelineSeverityCapped
	// TimelineItemExpectedOverdue 计划内的中断转成正常故障（内容在 Expected）
	TimelineItemExpectedOverdue = TimelineExpectedOverdue
)

// OwnerChangeDetail 认领 / 转交 / 放手那一条时间线的内容（结构化，读回时不解析文字）
// ConditionMatchDetail 告警条件并入的时间线详情（结构化，读时不解析文字）
type ConditionMatchDetail struct {
	ConditionID string `json:"conditionId"` // 条件编号（同一段里不重复记）；自带检测为空串
	Condition   string `json:"condition"`   // 条件名；自带检测为空串
	Severity    string `json:"severity"`    // 条件的严重度
	// DetectorKey / Target 自带检测并入时：哪一项、哪个域名（用户条件为空串）
	DetectorKey string `json:"detectorKey,omitempty"`
	Target      string `json:"target,omitempty"`
}

type OwnerChangeDetail struct {
	Actor string `json:"actor"`          // 谁做的
	To    string `json:"to,omitempty"`   // 转交给谁
	Note  string `json:"note,omitempty"` // 转交时的留言
	// Accepted 认领的是转交给自己、还在等接手的那一起（这一条是接手）
	Accepted bool `json:"accepted,omitempty"`
}

// IncidentTimelineItem 时间线的一条展示记录
type IncidentTimelineItem struct {
	At       time.Time  `json:"at"`
	Kind     string     `json:"kind"`
	Risk     *int       `json:"risk,omitempty"`     // 0–100
	Severity string     `json:"severity,omitempty"` // severity_raised 的新档位
	Count    int        `json:"count,omitempty"`    // anomaly：合并了几条
	FirstAt  *time.Time `json:"firstAt,omitempty"`  // anomaly：第一条
	LastAt   *time.Time `json:"lastAt,omitempty"`   // anomaly：最后一条
	Detail   string     `json:"detail,omitempty"`   // note：原文
	Reason   string     `json:"reason,omitempty"`   // recovery_started：subject_deleted = 对象已删除（不是风险回落）
	Actor    string     `json:"actor,omitempty"`    // claimed / handed_off / released：谁做的
	Target   string     `json:"target,omitempty"`   // handed_off：转给谁
	Note     string     `json:"note,omitempty"`     // handed_off：留言；plan_verified：核实的人写的那句话
	// Condition condition_matched：哪条告警条件命中、并进了这起事件（严重度在 Severity）
	Condition string `json:"condition,omitempty"`
	// ConditionHidden condition_matched：看的人没有通知设置的权限，条件名不给（Condition 为空串）
	ConditionHidden bool `json:"conditionHidden,omitempty"`
	// Detector condition_matched：自带检测并进来时是哪一项、哪个域名（用户条件为 nil）
	Detector *IncidentDetector `json:"detector,omitempty"`
	// Plan plan_*：哪个方案、改什么、改哪个对象、结果的说明代码（批准人在 Actor）
	Plan *IncidentTimelinePlan `json:"plan,omitempty"`
	// Expected expected_overdue：原来算哪一种计划内、为什么转成正常故障
	Expected *ExpectedOverdueDetail `json:"expected,omitempty"`
	// Skip investigation_skipped：为什么没有重新自动调查、上次在几点
	Skip *InvestigationSkip `json:"skip,omitempty"`
	// FollowedBy followed_by：另开的后一起、恢复后稳定了多久、当时的门槛
	FollowedBy *FollowedByDetail `json:"followedBy,omitempty"`
	// Failure investigation_failed：哪一步、人点的还是自动、原因、开始时刻（谁点的与补充说明在 Actor / Note）
	Failure *InvestigationFailure `json:"failure,omitempty"`
	// Cap severity_capped：封在哪一档、风险本来该到哪一档、原因码与当时的副本数
	Cap *SeverityCap `json:"cap,omitempty"`
}

// IncidentTimelinePlan 方案那几条时间线展示记录的内容
type IncidentTimelinePlan struct {
	ID        string `json:"id"`
	Change    string `json:"change"`    // 改动类型
	Namespace string `json:"namespace"` // 改动的对象：命名空间与名字
	Name      string `json:"name"`
	Code      string `json:"code"` // 结果的说明代码；没有为空串
	// TakenOver plan_failed：对象被谁接管了、所以停下交给人；没有为 null
	TakenOver *PlanTakenOver `json:"takenOver"`
	// Execution 这一步说的那条指令执行没有、凭什么知道的（model.PlanExec*；plan_rolled_back、plan_rollback_failed 说的是改回去那条）；
	// 别的条目、抓剖析与改版前的为空串
	Execution string `json:"execution"`
	// Auto plan_approved：AtlHyper 按白名单自己执行的（不是人批准的）
	Auto bool `json:"auto"`
	// Gaps plan_approved：批准那一刻缺的几项（自动执行要的几项；人批准照常执行）；plan_auto_held：缺了哪几项所以没自动执行。
	// 别的条目与改版前批准的为空数组
	Gaps []PlanNeedGap `json:"gaps"`
}

// IncidentStats 事件统计
type IncidentStats struct {
	TotalIncidents  int              `json:"totalIncidents"`
	ActiveIncidents int              `json:"activeIncidents"`
	MTTR            float64          `json:"mttr"`
	RecurrenceRate  float64          `json:"recurrenceRate"`
	BySeverity      map[string]int   `json:"bySeverity"`
	ByState         map[string]int   `json:"byState"`
	TopRootCauses   []RootCauseCount `json:"topRootCauses"`
}

// RootCauseCount 根因统计
type RootCauseCount struct {
	EntityKey string `json:"entityKey"`
	Count     int    `json:"count"`
}

// IncidentPattern 历史事件模式
// IncidentSimilar 同一主体在这起事件开始前 WindowDays 天里出过的事件（不含这一起）
type IncidentSimilar struct {
	WindowDays int `json:"windowDays"`
	Count      int `json:"count"`
	// MedianDurationS 一般持续多久（中位数，一起很长的不会把它拉高）；能算时长的不到 2 起为 null。MaxDurationS 最长的一起；没有时为 0。
	// 时长都是异常持续（到风险回落），旧事件含当时的清除保持期；失联关闭的（不知道何时结束）不算在内
	MedianDurationS *int64 `json:"medianDurationS"`
	MaxDurationS    int64  `json:"maxDurationS"`
	// MeasuredCount 中位数与最长按几起算的（Count 里去掉失联关闭的）；LostCount 失联关闭、没算进时长的几起
	MeasuredCount int                   `json:"measuredCount"`
	LostCount     int                   `json:"lostCount"`
	Recent        []IncidentSimilarItem `json:"recent"` // 最近的几起，新的在前
}

// IncidentSimilarItem 以前的一起
type IncidentSimilarItem struct {
	ID        string    `json:"id"`
	StartedAt time.Time `json:"startedAt"`
	DurationS int64     `json:"durationS"`
	Severity  string    `json:"severity"`
	State     string    `json:"state"`
	// EndUnknown 那一起因失联关闭：不知道何时结束，页面不写时长（durationS 照旧；中位数与最长不算它）
	EndUnknown bool `json:"endUnknown"`
}

type IncidentPattern struct {
	EntityKey      string      `json:"entityKey"`
	PatternCount   int         `json:"patternCount"`
	AvgDuration    float64     `json:"avgDuration"`
	LastOccurrence time.Time   `json:"lastOccurrence"`
	CommonMetrics  []string    `json:"commonMetrics"`
	Incidents      []*Incident `json:"incidents"`
}

// IncidentQueryOpts 事件查询选项
type IncidentQueryOpts struct {
	ClusterID string
	State     string
	Severity  string
	// From / To 按开始时间切，左闭右开 [From, To)；零值不限
	From   time.Time
	To     time.Time
	Limit  int
	Offset int
	// Grouped 受影响事件不单独列出（折叠到源头的 Impacted 里）
	Grouped bool
	// Phase PhaseActive = 进行中（warning / incident）；PhaseResolved = 已恢复（recovery / stable）；空 = 不限
	Phase string
	// Unowned 只要进行中且没人认领的（计划内的中断不需要认领，不在里面）
	Unowned bool
	// PostmortemPending 只要已恢复、复盘还没完成的：复盘记录在 PostmortemPendingStatuses 里，
	// 或还没有记录且严重度在 PostmortemRequiredSeverities 里（状态与严重度由调用方按复盘的规则给）
	PostmortemPending            bool
	PostmortemPendingStatuses    []string
	PostmortemRequiredSeverities []string
	// Expected 计划内的中断：ExpectedExclude 不列、ExpectedOnly 只列；空 = 都列。转成正常故障的不算计划内
	Expected string
	// ExcludeSubjectNamespaces 主体在这些命名空间里的事件不算（列表与总数都不算）：给 AI 的事件先去掉测试工具名单再分页、计数
	ExcludeSubjectNamespaces []string
}

// 事件列表的阶段筛选
const (
	PhaseActive   = "active"
	PhaseResolved = "resolved"
)

// IncidentCounts 事件列表各筛选的个数（与列表同一个集群、同一种归并视图）
type IncidentCounts struct {
	All               int `json:"all"`
	Active            int `json:"active"`
	Resolved          int `json:"resolved"`
	Unowned           int `json:"unowned"`
	PostmortemPending int `json:"postmortemPending"`
	// Expected 计划内的中断有几起（上面各项都不含它们；转成正常故障的不算计划内）
	Expected int `json:"expected"`
}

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

// MemberSignal 事件里一个成员的一个异常指标（按成员 × 指标，不合并）：故障链按它定每一环开始出问题的时刻
type MemberSignal struct {
	EntityKey string    `json:"entityKey"`
	Metric    string    `json:"metric"`
	FirstSeen time.Time `json:"firstSeen"`
	LastSeen  time.Time `json:"lastSeen"`
	Hits      int       `json:"hits"`
	MaxScore  float64   `json:"maxScore"`
}

// RiskPoint 集群风险分的一点（每分钟一点，0–100）
type RiskPoint struct {
	At    time.Time `json:"at"`
	Score float64   `json:"score"`
}

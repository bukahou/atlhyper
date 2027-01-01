// baseline.go 基线与异常读数：一个对象一项指标学到的基线、一次判断的结果，与不看基线的兜底阈值。

package aiops

import (
	"time"

	"AtlHyper/model_v3/cluster"
)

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
	// TooFew 这一点背后的个数太少（见 MinFailures）：照样学进平时，偏离再大、触了硬线也不判异常
	TooFew bool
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
	MetricDBPoolSaturated: 1,
}

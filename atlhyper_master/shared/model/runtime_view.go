package model

// 服务详情「运行时」页签：服务自己上报的运行时指标（OpenTelemetry），各 Pod 合计。没上报时 Instrumented 为 false。

// RuntimePoint 一个时间点
type RuntimePoint struct {
	At    string  `json:"at"` // RFC 3339
	Value float64 `json:"value"`
}

// 连接池的状态
const (
	RuntimePoolOK        = "ok"        // 有余量
	RuntimePoolBusy      = "busy"      // 在用接近上限
	RuntimePoolSaturated = "saturated" // 在用到了上限，后面有人排队
	RuntimePoolUnknown   = "unknown"   // 没报上限，判断不了
)

// RuntimeNoMetrics 没接入的原因：这个服务在这段时间里没报任何运行时指标
const RuntimeNoMetrics = "no_metrics"

// RuntimeAnomalyPoolSaturated 异常代码：连接池占满且有排队
const RuntimeAnomalyPoolSaturated = "runtime.pool_saturated"

// ServiceRuntimePool 一个连接池（最新值；没报的项为 null）
type ServiceRuntimePool struct {
	Name      string   `json:"name"`
	Used      *float64 `json:"used"`
	Max       *float64 `json:"max"`
	Pending   *float64 `json:"pending"`
	WaitP95Ms *float64 `json:"waitP95Ms"`
	State     string   `json:"state"`
	// UsedSeries / PendingSeries 在用的连接与排队的请求（画图用）
	UsedSeries    []RuntimePoint `json:"usedSeries"`
	PendingSeries []RuntimePoint `json:"pendingSeries"`
}

// RuntimeAnomaly 从什么时候起出了什么问题
type RuntimeAnomaly struct {
	Code  string `json:"code"`
	Pool  string `json:"pool"`
	Since string `json:"since"`
}

// RuntimePods 时间窗终点时还在上报的 Pod / 这个服务的 Pod
type RuntimePods struct {
	Reporting int `json:"reporting"`
	Total     int `json:"total"`
}

// ServiceRuntime GET /api/v2/observe/runtime/{namespace}/{service}
type ServiceRuntime struct {
	Instrumented bool `json:"instrumented"`
	// Reason 没接入的原因（RuntimeNoMetrics）；接入时为空串
	Reason      string      `json:"reason"`
	Language    string      `json:"language"` // go / jvm / 空串（只有连接池指标时）
	Pods        RuntimePods `json:"pods"`
	StepSeconds int         `json:"stepSeconds"`
	From        string      `json:"from"`
	To          string      `json:"to"`
	// TruncatedFrom 数据太多截掉了更早的：曲线从这一刻（UTC 的 RFC 3339）起；没截为 null
	TruncatedFrom *string `json:"truncatedFrom"`
	// Goroutines Go 协程数 / JVM 线程数（各 Pod 合计）；没报时为空数组
	Goroutines []RuntimePoint `json:"goroutines"`
	// HeapBytes Go 运行时占用的内存（不含栈）/ JVM 堆
	HeapBytes []RuntimePoint `json:"heapBytes"`
	// GoroutinesBand / HeapBytesBand 两条曲线平时的范围（AIOps 基线，各 Pod 合计，与曲线同一口径）；
	// 冷启动时 Learning（页面不画带）；没接入或基线里没有这一项时为 null
	GoroutinesBand *ServiceMetricRange `json:"goroutinesBand"`
	HeapBytesBand  *ServiceMetricRange `json:"heapBytesBand"`
	// GCPauseP99Ms 回收停顿在整段时间里的 P99（只有 JVM 报；Go 的约定没有这一项）
	GCPauseP99Ms *float64 `json:"gcPauseP99Ms"`
	// GCPauseSeries 每格回收停顿的 P99（毫秒）；没报时为空数组，这一格没有回收时不出点
	GCPauseSeries []RuntimePoint       `json:"gcPauseSeries"`
	Pools         []ServiceRuntimePool `json:"pools"`
	Anomalies     []RuntimeAnomaly     `json:"anomalies"`
	// Metrics 报了哪些统一名（「有哪些」）
	Metrics []string `json:"metrics"`
	// Insight 顶上那句结论（代码 + 参数）；没接入时为 null
	Insight *Insight `json:"insight"`
}

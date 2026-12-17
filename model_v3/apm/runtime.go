package apm

import "time"

// 服务运行时指标的统一名清单：查询只认统一名，底层名字（OpenTelemetry 语义约定，及仍在流行的旧名）只在这里对应。
//
// 核对来源：OpenTelemetry 语义约定的 Go 运行时（go.*，contrib/instrumentation/runtime 上报）、JVM（jvm.*，稳定）、
// 数据库连接池（db.client.connection.*，新名；不少 SDK 仍发旧名 db.client.connections.*，单位与属性名不同）。
// Go 的新约定没有「垃圾回收停顿」，回收停顿只有 JVM 有（jvm.gc.duration）。

// 统一名
const (
	RuntimeGoroutines  = "runtime.goroutines" // Go 协程数 / JVM 线程数
	RuntimeHeapBytes   = "runtime.heap_bytes" // Go 运行时占用的内存（不含栈）/ JVM 堆
	RuntimeGCPause     = "runtime.gc_pause"   // 回收停顿（直方图，只有 JVM）
	RuntimePoolUsed    = "db.pool.used"       // 连接池在用
	RuntimePoolIdle    = "db.pool.idle"       // 连接池空闲
	RuntimePoolMax     = "db.pool.max"        // 连接池上限
	RuntimePoolPending = "db.pool.pending"    // 排队等连接的请求
	RuntimePoolWait    = "db.pool.wait_time"  // 等一个连接要多久（直方图）
)

// 语言（由出现了哪一组指标判断）
const (
	RuntimeLangGo  = "go"
	RuntimeLangJVM = "jvm"
)

// RuntimeSource 一个底层指标怎么对到统一名
type RuntimeSource struct {
	Unified string
	Name    string // 底层指标名
	Lang    string // 只有这种语言才有（连接池为空：哪种语言都可能有）
	// Attr / Value 只取这个属性等于这个值的序列（如 go.memory.type = other）；为空不筛
	Attr  string
	Value string
	// PoolAttr 连接池名所在的属性（连接池指标才有）
	PoolAttr string
	// Scale 换成统一单位（字节、毫秒、个）要乘的数
	Scale float64
	// Legacy 是旧约定的名字（接入体检据此判「旧名」）
	Legacy bool
}

// RuntimeSumSources 求和 / 上下计数类（ClickHouse 的 otel_metrics_sum；UpDownCounter 也在这张表）
var RuntimeSumSources = []RuntimeSource{
	{Unified: RuntimeGoroutines, Name: "go.goroutine.count", Lang: RuntimeLangGo, Scale: 1},
	{Unified: RuntimeHeapBytes, Name: "go.memory.used", Lang: RuntimeLangGo, Attr: "go.memory.type", Value: "other", Scale: 1},
	{Unified: RuntimeGoroutines, Name: "jvm.thread.count", Lang: RuntimeLangJVM, Scale: 1},
	{Unified: RuntimeHeapBytes, Name: "jvm.memory.used", Lang: RuntimeLangJVM, Attr: "jvm.memory.type", Value: "heap", Scale: 1},
	// 连接池：新名
	{Unified: RuntimePoolUsed, Name: "db.client.connection.count", Attr: "db.client.connection.state", Value: "used", PoolAttr: "db.client.connection.pool.name", Scale: 1},
	{Unified: RuntimePoolIdle, Name: "db.client.connection.count", Attr: "db.client.connection.state", Value: "idle", PoolAttr: "db.client.connection.pool.name", Scale: 1},
	{Unified: RuntimePoolMax, Name: "db.client.connection.max", PoolAttr: "db.client.connection.pool.name", Scale: 1},
	{Unified: RuntimePoolPending, Name: "db.client.connection.pending_requests", PoolAttr: "db.client.connection.pool.name", Scale: 1},
	// 连接池：旧名
	{Unified: RuntimePoolUsed, Name: "db.client.connections.usage", Attr: "state", Value: "used", PoolAttr: "pool.name", Scale: 1, Legacy: true},
	{Unified: RuntimePoolIdle, Name: "db.client.connections.usage", Attr: "state", Value: "idle", PoolAttr: "pool.name", Scale: 1, Legacy: true},
	{Unified: RuntimePoolMax, Name: "db.client.connections.max", PoolAttr: "pool.name", Scale: 1, Legacy: true},
	{Unified: RuntimePoolPending, Name: "db.client.connections.pending_requests", PoolAttr: "pool.name", Scale: 1, Legacy: true},
}

// RuntimeHistogramSources 直方图（otel_metrics_histogram），统一成毫秒
var RuntimeHistogramSources = []RuntimeSource{
	{Unified: RuntimeGCPause, Name: "jvm.gc.duration", Lang: RuntimeLangJVM, Scale: 1000},
	{Unified: RuntimePoolWait, Name: "db.client.connection.wait_time", PoolAttr: "db.client.connection.pool.name", Scale: 1000},
	{Unified: RuntimePoolWait, Name: "db.client.connections.wait_time", PoolAttr: "pool.name", Scale: 1, Legacy: true}, // 旧名单位就是毫秒
}

// RuntimeValue 一个时间桶里一个统一名的值（各 Pod 合计）
type RuntimeValue struct {
	At    time.Time `json:"at"`
	Value float64   `json:"value"`
}

// RuntimeSeries 一个统一名（连接池指标按池分）的一串值
type RuntimeSeries struct {
	Metric string         `json:"metric"`
	Pool   string         `json:"pool"` // 连接池名；不是连接池指标为空串
	Points []RuntimeValue `json:"points"`
}

// RuntimeQuantile 直方图在整个时间范围里的分位数（毫秒）
type RuntimeQuantile struct {
	Metric string  `json:"metric"`
	Pool   string  `json:"pool"`
	P95    float64 `json:"p95"`
	P99    float64 `json:"p99"`
	Count  uint64  `json:"count"`
}

// RuntimeData 一个服务的运行时指标（Agent 按统一名查好、各 Pod 合计；Master 组装成页面要的样子）
// ServiceRuntimeNow 一个服务运行时的最新值（各 Pod 合计；Agent 每轮带进快照，供基线判异常）。没上报的项为 nil
type ServiceRuntimeNow struct {
	Service    string           `json:"service"`
	Namespace  string           `json:"namespace"`
	Language   string           `json:"language"` // go / jvm；都没有时为空串
	Goroutines *float64         `json:"goroutines,omitempty"`
	HeapBytes  *float64         `json:"heapBytes,omitempty"`
	Pools      []RuntimePoolNow `json:"pools,omitempty"`
}

// RuntimePoolNow 一个连接池的最新值；没上报的项为 nil
type RuntimePoolNow struct {
	Name    string   `json:"name"`
	Used    *float64 `json:"used,omitempty"`
	Max     *float64 `json:"max,omitempty"`
	Pending *float64 `json:"pending,omitempty"`
}

// Saturated 占满：在用到了上限、而且有请求在排队等连接
func (p RuntimePoolNow) Saturated() bool {
	return p.Used != nil && p.Max != nil && p.Pending != nil && *p.Max > 0 && *p.Used >= *p.Max && *p.Pending > 0
}

type RuntimeData struct {
	StepSeconds int               `json:"stepSeconds"`
	Language    string            `json:"language"` // go / jvm；都没有时为空串
	Pods        []string          `json:"pods"`     // 时间窗终点时还在上报的 Pod
	Series      []RuntimeSeries   `json:"series"`   // 每格合计这一格末尾同时在报的 Pod
	Quantiles   []RuntimeQuantile `json:"quantiles"`
	// QuantileSeries 直方图每格的 P99（毫秒；目前只有回收停顿，只有 JVM 报）；没报时不带，旧版 Agent 也不带
	QuantileSeries []RuntimeSeries `json:"quantileSeries,omitempty"`
	// TruncatedFrom 行数到了上限时截掉了更早的，曲线从这一格起；没截为 nil
	TruncatedFrom *time.Time `json:"truncatedFrom,omitempty"`
}

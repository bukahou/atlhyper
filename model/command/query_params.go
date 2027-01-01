package command

import (
	"errors"
	"fmt"
	"time"
)

// 查询类指令（链路 / 日志 / 指标）的共享参数。
//
// Master 用 ToParams 生成、发送前 Validate；Agent 用 ParseParams 解析、执行前再 Validate。
// 键名沿用既有的 snake_case（线上形状不变）；类型不对时解析失败，⛔ 不再按零值继续。
// 时间：since 为 Go 时长（如 15m）；start_time / end_time 为 RFC 3339，须成对出现，给了就优先于 since。

// QueryParams 查询类指令参数的共同行为
type QueryParams interface {
	ToParams() map[string]any
	Validate() error
}

// 链路查询的子动作
const (
	TraceListTraces   = "list_traces" // 默认
	TraceListServices = "list_services"
	TraceCorrelations = "get_correlations"
	// TraceRequestBreakdown 一个服务（或它的一个接口）收到的请求从哪来：按调用方、来源、接口数个数
	TraceRequestBreakdown = "request_breakdown"
	TraceTopology         = "get_topology"
	TraceListOperations   = "list_operations"
	// TraceOperationLatency 一个接口收到的请求的次数与耗时分布（[]apm.RequestStats，加起来就是整段）；
	// TraceOperationRequests 它的一个个请求，慢的在前（[]apm.OperationRequest）。旧版 Station 不认这两个，按参数不对拒绝
	TraceOperationLatency  = "operation_latency"
	TraceOperationRequests = "operation_requests"
	TraceHTTPStats         = "http_stats"
	TraceDBStats           = "db_stats"
	TraceServiceSeries     = "service_series"
	TraceServicesSeries    = "services_series" // 各服务按时间桶的统计（服务列表的迷你曲线）
	TraceErrorGroups       = "error_groups"    // 错误合并：按服务（命名空间、服务名、环境）+ 错误类型 + 出错的操作分组计数
	// 调用大模型的链路（大模型约定的 span）
	TraceGenAIUses    = "genai_uses"    // 每天每个用途的用量
	TraceGenAICalls   = "genai_calls"   // 时间范围里的每次调用
	TraceGenAICall    = "genai_call"    // 一次调用的每一段（不含内容）
	TraceGenAIContent = "genai_content" // 一次调用的每一段带提示词和回答（服务采集了才有）
)

// 日志查询的子动作
const (
	LogsList      = ""          // 默认：日志列表
	LogsHistogram = "histogram" // 按时间分桶的计数
)

// 日志按来处分两类。容器日志 = 没有服务名的那些：由每台节点上的 Agent 从容器的标准输出收来，只知道是哪个容器打的；
// 应用自己经 OTel SDK 上报的一定带服务名。容器日志的正文与直接看 Pod 日志要同一项权限
const (
	LogKindAll = "all" // 两类都要
	LogKindApp = "app" // 只要应用日志
	// LogKindContainer 只要容器输出（没有服务名的那些）；旧版 Station 不认，按参数不对拒绝
	LogKindContainer = "container"
)

// 指标查询的子动作
const (
	MetricsSummary    = "get_summary" // 默认
	MetricsListAll    = "list_all"
	MetricsGetNode    = "get_node"
	MetricsGetSeries  = "get_series"
	MetricsGetHistory = "get_history"
	// MetricsCapacityDaily 容量：节点内存、节点各分区与 PVC 每天的最大用量（since 为回看多久）
	MetricsCapacityDaily = "capacity_daily"
	// MetricsCapacityUsage 容量：各容器在窗口内 CPU 与内存的 P95 和最大值（since 为窗口）
	MetricsCapacityUsage = "capacity_usage"
	// MetricsGetRuntime 一个服务自己上报的运行时指标（协程、内存、回收、连接池）
	MetricsGetRuntime = "get_runtime"
	// MetricsGetPodSeries 一个 Pod 的 CPU 或内存曲线（kubelet 统计）
	MetricsGetPodSeries = "get_pod_series"
	// MetricsGetWorkloadSeries 一个工作负载所有 Pod 的 CPU 或内存曲线（每格的平均与最高）
	MetricsGetWorkloadSeries = "get_workload_series"
	// MetricsVolumeSeries 一个命名空间里各 PVC（或给定的一个）按格的用量（告警条件回放）
	MetricsVolumeSeries = "volume_series"
	// MetricsMiddlewareHistory 一套数据库、缓存各实例（namespace 与 pods）的曲线
	MetricsMiddlewareHistory = "middleware_history"
	// MetricsProgramUsage 一台节点或外面的机器上每个程序用了多少（start_time 与 end_time，或 since）
	MetricsProgramUsage = "program_usage"
	// MetricsNodeDiskFullest 一个节点每格里最满的已挂载分区的用量（告警条件「磁盘」回放；与实时读数同一批分区，
	// 节点详情的磁盘曲线另是根分区，见 get_history）
	MetricsNodeDiskFullest = "node_disk_fullest"
	// MetricsHourStats 各台机器、各网址按整点小时的统计（parts 与 ranges，见 HourStatsParams），主控存成更长的历史
	MetricsHourStats = "hour_stats"
)

// 取值范围（Agent 侧仓库也按这些上限截断）
// errEnvGroup env_group 不是认识的写法
var errEnvGroup = errors.New("env_group 要写成 production、dev 这样的一组（小写，不超过 128 个字符）")

const (
	MaxTraceLimit = 2000
	MaxLogLimit   = 500
	// MaxLogRows 日志列表往前翻最多到第几条（offset + limit 不超过它）：再往前请缩小时间范围或加筛选
	MaxLogRows  = 2000
	maxIDLength = 128
	// maxUseNameLength 大模型调用的用途名（智能体名、入口段名）最多多少字节
	maxUseNameLength = 256
	// MaxCapacitySince 容量两个子动作最多回看多久（ClickHouse 只留 7 天，多给也取不到）
	MaxCapacitySince = 8 * 24 * time.Hour

	// error_groups：时间范围上限（ClickHouse 只留 7 天）、过去几天的「同一时段」、每组样例条数
	MaxErrorGroupsWindow = 7 * 24 * time.Hour
	MaxErrorBaselineDays = 7
	MaxErrorSamples      = 10
	// 指定分桶宽度时：最细 1 分钟，最多 2100 个桶（7 天按 5 分钟是 2016 个）
	MinErrorStepSeconds = 60
	MaxErrorStepBuckets = 2100
)

var (
	traceSubActions   = setOf(TraceListTraces, TraceListServices, TraceCorrelations, TraceRequestBreakdown, TraceTopology, TraceListOperations, TraceOperationLatency, TraceOperationRequests, TraceHTTPStats, TraceDBStats, TraceServiceSeries, TraceServicesSeries, TraceEdgeSeries, TraceErrorGroups, TraceHourStats, TraceGenAIUses, TraceGenAICalls, TraceGenAICall, TraceGenAIContent)
	tracesNeedService = setOf(TraceRequestBreakdown, TraceOperationLatency, TraceOperationRequests, TraceHTTPStats, TraceDBStats, TraceServiceSeries, TraceGenAICall, TraceGenAIContent)
	tracesNeedTraceID = setOf(TraceGenAICall, TraceGenAIContent)
	metricsSubActions = setOf(MetricsSummary, MetricsListAll, MetricsGetNode, MetricsGetSeries, MetricsGetHistory, MetricsCapacityDaily, MetricsCapacityUsage, MetricsGetRuntime,
		MetricsGetPodSeries, MetricsGetWorkloadSeries, MetricsVolumeSeries, MetricsIngressSeries, MetricsMiddlewareHistory, MetricsNodeDiskFullest, MetricsProgramUsage, MetricsHourStats)
	correlationModes = setOf("", "failure", "latency")
	traceSorts       = setOf("", TraceSortDurationDesc)
)

func setOf(items ...string) map[string]bool {
	m := make(map[string]bool, len(items))
	for _, it := range items {
		m[it] = true
	}
	return m
}

// TimeWindow 查询的时间范围
type TimeWindow struct {
	Since     string `json:"since,omitempty"`
	StartTime string `json:"start_time,omitempty"`
	EndTime   string `json:"end_time,omitempty"`
}

// SinceOr since 换成时长；没给时用 def（Validate 已保证格式正确）
func (w TimeWindow) SinceOr(def time.Duration) time.Duration {
	if d, err := ParseSince(w.Since); err == nil {
		return d
	}
	return def
}

// Range 从什么时候到什么时候；都没给时是到 now 为止的 def（Validate 已保证格式正确）
func (w TimeWindow) Range(now time.Time, def time.Duration) (from, to time.Time) {
	from, err := time.Parse(time.RFC3339Nano, w.StartTime)
	if to, also := time.Parse(time.RFC3339Nano, w.EndTime); err == nil && also == nil {
		return from, to
	}
	return now.Add(-w.SinceOr(def)), now
}

// Validate 起止成对、格式对、起早于止
func (w TimeWindow) Validate() error {
	if w.Since != "" {
		if _, err := ParseSince(w.Since); err != nil {
			return err
		}
	}
	if (w.StartTime == "") != (w.EndTime == "") {
		return errors.New("start_time 与 end_time 须成对给出")
	}
	if w.StartTime == "" {
		return nil
	}
	start, err := time.Parse(time.RFC3339Nano, w.StartTime)
	if err != nil {
		return fmt.Errorf("start_time 须为 RFC 3339 时间，收到 %q", w.StartTime)
	}
	end, err := time.Parse(time.RFC3339Nano, w.EndTime)
	if err != nil {
		return fmt.Errorf("end_time 须为 RFC 3339 时间，收到 %q", w.EndTime)
	}
	if !start.Before(end) {
		return errors.New("start_time 须早于 end_time")
	}
	return nil
}

// maxNamespaceLength K8s 命名空间名字的上限（DNS label）
const maxNamespaceLength = 63

package command

import (
	"errors"
	"fmt"
	"regexp"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/metrics"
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
	TraceListTraces     = "list_traces" // 默认
	TraceListServices   = "list_services"
	TraceCorrelations   = "get_correlations"
	TraceTopology       = "get_topology"
	TraceListOperations = "list_operations"
	TraceHTTPStats      = "http_stats"
	TraceDBStats        = "db_stats"
	TraceServiceSeries  = "service_series"
	TraceServicesSeries = "services_series" // 各服务按时间桶的统计（服务列表的迷你曲线）
	TraceErrorGroups    = "error_groups"    // 错误合并：按服务（命名空间、服务名、环境）+ 错误类型 + 出错的操作分组计数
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
	// MetricsNodeDiskFullest 一个节点每格里最满的已挂载分区的用量（告警条件「磁盘」回放；与实时读数同一批分区，
	// 节点详情的磁盘曲线另是根分区，见 get_history）
	MetricsNodeDiskFullest = "node_disk_fullest"
)

// 取值范围（Agent 侧仓库也按这些上限截断）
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

// TraceSortDurationDesc 链路列表按耗时倒序；不填按时间倒序
const TraceSortDurationDesc = "duration_desc"

var (
	traceSubActions   = setOf(TraceListTraces, TraceListServices, TraceCorrelations, TraceTopology, TraceListOperations, TraceHTTPStats, TraceDBStats, TraceServiceSeries, TraceServicesSeries, TraceEdgeSeries, TraceErrorGroups, TraceGenAIUses, TraceGenAICalls, TraceGenAICall, TraceGenAIContent)
	tracesNeedService = setOf(TraceHTTPStats, TraceDBStats, TraceServiceSeries, TraceGenAICall, TraceGenAIContent)
	tracesNeedTraceID = setOf(TraceGenAICall, TraceGenAIContent)
	metricsSubActions = setOf(MetricsSummary, MetricsListAll, MetricsGetNode, MetricsGetSeries, MetricsGetHistory, MetricsCapacityDaily, MetricsCapacityUsage, MetricsGetRuntime,
		MetricsGetPodSeries, MetricsGetWorkloadSeries, MetricsVolumeSeries, MetricsIngressSeries, MetricsNodeDiskFullest)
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

func (w TimeWindow) validate() error {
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

// QueryTracesParams query_traces 指令的参数
type QueryTracesParams struct {
	SubAction string `json:"sub_action,omitempty"` // 见 Trace* 常量；空 = list_traces
	TimeWindow
	Service string `json:"service,omitempty"`
	// Namespace service_series / list_traces / http_stats / db_stats / correlations / error_groups：只看这个命名空间里的服务（与服务列表同一个命名空间取法）；
	// 空 = 不分命名空间
	Namespace string `json:"namespace,omitempty"`
	// Env 与 Namespace 同几个子动作：只看这个环境（deployment.environment.name，旧名 deployment.environment）的；
	// 不给（nil）= 全部环境，给空串 = 只要没报环境的。旧版 Agent 不认这一项（按全部环境查）
	Env           *string `json:"env,omitempty"`
	Operation     string  `json:"operation,omitempty"`
	MinDurationMs float64 `json:"min_duration_ms,omitempty"`
	Limit         int     `json:"limit,omitempty"`
	Sort          string  `json:"sort,omitempty"` // 空 = 按时间倒序；duration_desc = 按耗时倒序
	StatusCode    string  `json:"status_code,omitempty"`
	// StatusClass list_traces：按一类 HTTP 状态码查（1xx–5xx），与 StatusCode 二选一
	StatusClass string `json:"status_class,omitempty"`
	Method      string `json:"method,omitempty"`
	Mode        string `json:"mode,omitempty"` // get_correlations：failure（默认）/ latency

	// 以下只给 error_groups 用
	// Group 为 true 时 Service + Operation + ErrorType + Peer 恰好指定一种错误（ErrorType 可以是空串 = 没有异常事件的那一种；
	// Peer 可以是空串 = 收请求一侧的段）
	Group        bool   `json:"group,omitempty"`
	ErrorType    string `json:"error_type,omitempty"`
	Peer         string `json:"peer,omitempty"`
	Class        string `json:"class,omitempty"`         // Group 时：错误的类别（apm.ErrorGroupKey.Class；空串 = 服务端的）
	Series       bool   `json:"series,omitempty"`        // 要每个分组的分桶次数
	BaselineDays int    `json:"baseline_days,omitempty"` // 再查过去几天同一时段的次数（0 = 不查）
	Samples      int    `json:"samples,omitempty"`       // 每个分组带几条样例（0 = 1 条）
	// StepSeconds 分桶的宽度（只在 group + series 时可给，告警条件回放按它数一段时间里的次数）；0 = 按时间范围自动定
	StepSeconds int `json:"step_seconds,omitempty"`
	// EventTypesOnly error_groups：错误类型只认 span 事件、不认同一段日志记录里的（第 4 版的分法），只与 group 一起给。
	// 按拆之前那一种（异常类型为空）回放次数时用；旧版 Agent 不认这一项（它本来就只认 span 事件）
	EventTypesOnly bool `json:"event_types_only,omitempty"`
	// TraceID genai_call / genai_content：哪一条链路
	TraceID string `json:"trace_id,omitempty"`
	// TZ genai_uses：按这个时区切天（IANA 名，如 Asia/Tokyo；空 = UTC）
	TZ string `json:"tz,omitempty"`
	// Agent / Entry genai_calls：只要一种用途的调用（二选一）。Agent = invoke_agent 段的智能体名；
	// Entry = 没有智能体名的调用里这个服务最早那一段的名字
	Agent string `json:"agent,omitempty"`
	Entry string `json:"entry,omitempty"`
}

// TraceStatusClasses 链路列表能按哪几类 HTTP 状态码查
var TraceStatusClasses = map[string]bool{"1xx": true, "2xx": true, "3xx": true, "4xx": true, "5xx": true}

// tzName IANA 时区名的写法（字母、数字、_ + - /，最多 64 个字符）：执行方把它作为参数交给 ClickHouse 的 toDate
var tzName = regexp.MustCompile(`^[A-Za-z0-9_+\-/]{1,64}$`)

// Scope 按服务筛时的命名空间与环境
func (p QueryTracesParams) Scope() apm.ServiceScope {
	return apm.ServiceScope{Namespace: p.Namespace, Env: p.Env}
}

// Action 子动作（空按默认）
func (p QueryTracesParams) Action() string {
	if p.SubAction == "" {
		return TraceListTraces
	}
	return p.SubAction
}

// ToParams 转成 Command.Params
func (p QueryTracesParams) ToParams() map[string]any { return toParams(p) }

// Validate 子动作、各子动作的必填项与取值范围
func (p QueryTracesParams) Validate() error {
	action := p.Action()
	if !traceSubActions[action] {
		return fmt.Errorf("未知的链路查询 sub_action: %q", p.SubAction)
	}
	if tracesNeedService[action] && p.Service == "" {
		return fmt.Errorf("%s 须给出 service", action)
	}
	if tracesNeedTraceID[action] && p.TraceID == "" {
		return fmt.Errorf("%s 须给出 trace_id", action)
	}
	if len(p.TraceID) > maxIDLength {
		return errors.New("trace_id 不超过 128 个字符")
	}
	if p.Env != nil && len(*p.Env) > maxIDLength {
		return errors.New("env 不超过 128 个字符")
	}
	if p.Limit < 0 || p.Limit > MaxTraceLimit {
		return fmt.Errorf("limit 须在 0–%d 之间，收到 %d", MaxTraceLimit, p.Limit)
	}
	if p.MinDurationMs < 0 {
		return errors.New("min_duration_ms 不能为负")
	}
	if !correlationModes[p.Mode] {
		return fmt.Errorf("未知的 mode: %q", p.Mode)
	}
	if !traceSorts[p.Sort] {
		return fmt.Errorf("未知的 sort: %q", p.Sort)
	}
	if err := p.TimeWindow.validate(); err != nil {
		return err
	}
	if p.TZ != "" && (action != TraceGenAIUses || !tzName.MatchString(p.TZ)) {
		return fmt.Errorf("tz 只给 %s、要是 IANA 时区名，收到 %q", TraceGenAIUses, p.TZ)
	}
	if p.StatusClass != "" {
		switch {
		case !TraceStatusClasses[p.StatusClass]:
			return fmt.Errorf("status_class 只能是 1xx–5xx，收到 %q", p.StatusClass)
		case p.StatusCode != "":
			return errors.New("status_code 与 status_class 只能给一个")
		case action != TraceListTraces:
			return fmt.Errorf("status_class 只给 %s", TraceListTraces)
		}
	}
	if p.Agent != "" || p.Entry != "" {
		switch {
		case action != TraceGenAICalls:
			return fmt.Errorf("agent / entry 只给 %s", TraceGenAICalls)
		case p.Agent != "" && p.Entry != "":
			return errors.New("agent 与 entry 只能给一个")
		case len(p.Agent) > maxUseNameLength || len(p.Entry) > maxUseNameLength:
			return fmt.Errorf("agent / entry 不超过 %d 个字节", maxUseNameLength)
		}
	}
	if err := p.validateTraceStep(action); err != nil {
		return err
	}
	if action == TraceErrorGroups {
		return p.validateErrorGroups()
	}
	return nil
}

// validateErrorGroups error_groups 只认起止时间（分桶与「同一时段」要对齐到确定的时刻），最多 7 天
func (p QueryTracesParams) validateErrorGroups() error {
	if p.StartTime == "" {
		return errors.New("error_groups 须给出 start_time 与 end_time")
	}
	start, _ := time.Parse(time.RFC3339Nano, p.StartTime) // 格式已由 TimeWindow.validate 核对
	end, _ := time.Parse(time.RFC3339Nano, p.EndTime)
	if end.Sub(start) > MaxErrorGroupsWindow {
		return fmt.Errorf("error_groups 的时间范围最多 %s", MaxErrorGroupsWindow)
	}
	if p.Group && (p.Service == "" || p.Operation == "") {
		return errors.New("group 须同时给出 service 与 operation")
	}
	if p.BaselineDays < 0 || p.BaselineDays > MaxErrorBaselineDays {
		return fmt.Errorf("baseline_days 须在 0–%d 之间，收到 %d", MaxErrorBaselineDays, p.BaselineDays)
	}
	if p.Samples < 0 || p.Samples > MaxErrorSamples {
		return fmt.Errorf("samples 须在 0–%d 之间，收到 %d", MaxErrorSamples, p.Samples)
	}
	if p.EventTypesOnly && !p.Group {
		return errors.New("event_types_only 只能与 group 一起给")
	}
	if p.StepSeconds != 0 {
		if !p.Group || !p.Series {
			return errors.New("step_seconds 只能与 group、series 一起给")
		}
		if p.StepSeconds < MinErrorStepSeconds || p.StepSeconds%MinErrorStepSeconds != 0 {
			return fmt.Errorf("step_seconds 须是 %d 的整数倍，收到 %d", MinErrorStepSeconds, p.StepSeconds)
		}
		if end.Sub(start)/(time.Duration(p.StepSeconds)*time.Second) > MaxErrorStepBuckets {
			return fmt.Errorf("按 step_seconds 分桶最多 %d 个", MaxErrorStepBuckets)
		}
	}
	return nil
}

// QueryTraceDetailParams query_trace_detail 指令的参数
type QueryTraceDetailParams struct {
	TraceID string `json:"trace_id"`
}

// ToParams 转成 Command.Params
func (p QueryTraceDetailParams) ToParams() map[string]any { return toParams(p) }

// Validate trace_id 必填
func (p QueryTraceDetailParams) Validate() error {
	if p.TraceID == "" || len(p.TraceID) > maxIDLength {
		return errors.New("trace_id 必填且不超过 128 个字符")
	}
	return nil
}

// QueryLogsParams query_logs 指令的参数
type QueryLogsParams struct {
	SubAction string `json:"sub_action,omitempty"` // 空 = 日志列表；histogram = 直方图
	TimeWindow
	Query   string `json:"query,omitempty"`
	Service string `json:"service,omitempty"`
	// Namespace 服务所在的命名空间（service.namespace，其次 k8s.namespace.name）
	Namespace string `json:"namespace,omitempty"`
	// Env 只要这个环境的（与链路同一个取法）；不给（nil）= 全部环境，给空串 = 只要没报环境的。旧版 Agent 不认这一项（按全部环境查）
	Env     *string `json:"env,omitempty"`
	Level   string  `json:"level,omitempty"`
	Scope   string  `json:"scope,omitempty"`
	TraceID string  `json:"trace_id,omitempty"`
	SpanID  string  `json:"span_id,omitempty"`
	Limit   int     `json:"limit,omitempty"`
	Offset  int     `json:"offset,omitempty"`
	// HiddenNamespaces 不查这些命名空间的日志（测试工具名单；与 Namespace 同一取法），总数与条目都不含它们；空 = 不排除
	HiddenNamespaces []string `json:"hidden_namespaces,omitempty"`
}

// ToParams 转成 Command.Params
func (p QueryLogsParams) ToParams() map[string]any { return toParams(p) }

// Validate 子动作与取值范围
func (p QueryLogsParams) Validate() error {
	if p.SubAction != LogsList && p.SubAction != LogsHistogram {
		return fmt.Errorf("未知的日志查询 sub_action: %q", p.SubAction)
	}
	if p.Env != nil && len(*p.Env) > maxIDLength {
		return errors.New("env 不超过 128 个字符")
	}
	if p.Limit < 0 || p.Limit > MaxLogLimit {
		return fmt.Errorf("limit 须在 0–%d 之间，收到 %d", MaxLogLimit, p.Limit)
	}
	if p.Offset < 0 {
		return errors.New("offset 不能为负")
	}
	if p.Offset+p.Limit > MaxLogRows {
		return fmt.Errorf("最多往前翻到第 %d 条（offset + limit），收到 %d + %d", MaxLogRows, p.Offset, p.Limit)
	}
	if len(p.TraceID) > maxIDLength || len(p.SpanID) > maxIDLength {
		return errors.New("trace_id / span_id 不超过 128 个字符")
	}
	if len(p.Namespace) > maxNamespaceLength {
		return fmt.Errorf("namespace 不超过 %d 个字符", maxNamespaceLength)
	}
	return p.TimeWindow.validate()
}

// maxNamespaceLength K8s 命名空间名字的上限（DNS label）
const maxNamespaceLength = 63

// QueryMetricsParams query_metrics 指令的参数
type QueryMetricsParams struct {
	SubAction string `json:"sub_action,omitempty"` // 见 Metrics* 常量；空 = get_summary
	NodeName  string `json:"node_name,omitempty"`
	Metric    string `json:"metric,omitempty"`
	Since     string `json:"since,omitempty"`
	// get_runtime：哪个服务（service.name）、在哪个命名空间（空 = 不筛）、绝对时间（成对，优先于 since）
	Service   string `json:"service,omitempty"`
	Namespace string `json:"namespace,omitempty"`
	// Env get_runtime：只看这个环境的（不给 = 全部环境，给空串 = 只要没报环境的）。旧版 Agent 不认这一项（按全部环境查）
	Env       *string `json:"env,omitempty"`
	StartTime string  `json:"start_time,omitempty"`
	EndTime   string  `json:"end_time,omitempty"`
	// get_pod_series：哪个 Pod；get_workload_series：名下 Pod 的起名规则。两者的 Metric 是 cpu / memory
	Pod         string             `json:"pod,omitempty"`
	Owners      []metrics.PodOwner `json:"owners,omitempty"`
	StepSeconds int                `json:"step_seconds,omitempty"`
	// volume_series：哪个 PVC（空 = 命名空间里所有，最多 MaxVolumeSeriesPVCs 个）
	PVC string `json:"pvc,omitempty"`
}

// Action 子动作（空按默认）
func (p QueryMetricsParams) Action() string {
	if p.SubAction == "" {
		return MetricsSummary
	}
	return p.SubAction
}

// SinceOr since 换成时长；没给时用 def
func (p QueryMetricsParams) SinceOr(def time.Duration) time.Duration {
	return TimeWindow{Since: p.Since}.SinceOr(def)
}

// ToParams 转成 Command.Params
func (p QueryMetricsParams) ToParams() map[string]any { return toParams(p) }

// Validate 子动作与各子动作的必填项
func (p QueryMetricsParams) Validate() error {
	action := p.Action()
	if !metricsSubActions[action] {
		return fmt.Errorf("未知的指标查询 sub_action: %q", p.SubAction)
	}
	switch action {
	case MetricsGetNode, MetricsGetHistory, MetricsNodeDiskFullest:
		if p.NodeName == "" {
			return fmt.Errorf("%s 须给出 node_name", action)
		}
	case MetricsGetSeries:
		if p.NodeName == "" || p.Metric == "" {
			return fmt.Errorf("%s 须给出 node_name 与 metric", action)
		}
	case MetricsCapacityDaily, MetricsCapacityUsage:
		if d, err := ParseSince(p.Since); err == nil && d > MaxCapacitySince {
			return fmt.Errorf("%s 的 since 最多 %s，收到 %q", action, MaxCapacitySince, p.Since)
		}
	case MetricsGetRuntime:
		if p.Service == "" {
			return fmt.Errorf("%s 须给出 service", action)
		}
		if p.Env != nil && len(*p.Env) > maxIDLength {
			return errors.New("env 不超过 128 个字符")
		}
	case MetricsGetPodSeries, MetricsGetWorkloadSeries:
		if err := p.validatePodSeries(action); err != nil {
			return err
		}
	case MetricsVolumeSeries:
		if err := p.validateVolumeSeries(); err != nil {
			return err
		}
	case MetricsIngressSeries:
		if err := validateHistoryStep(action, TimeWindow{StartTime: p.StartTime, EndTime: p.EndTime}, p.StepSeconds); err != nil {
			return err
		}
	}
	if len(p.Namespace) > maxNamespaceLength {
		return fmt.Errorf("namespace 不超过 %d 个字符", maxNamespaceLength)
	}
	return TimeWindow{Since: p.Since, StartTime: p.StartTime, EndTime: p.EndTime}.validate()
}

// volume_series 的上限：最多几个 PVC、几格（7 天按 5 分钟是 2016 格）
const (
	MaxVolumeSeriesPVCs    = 20
	MaxVolumeSeriesBuckets = 2100
)

// validateVolumeSeries 命名空间必填、名字合法；since 不超过容量的回看上限；格宽是整分钟，格数有上限
func (p QueryMetricsParams) validateVolumeSeries() error {
	if p.Namespace == "" {
		return fmt.Errorf("%s 须给出 namespace", MetricsVolumeSeries)
	}
	if err := ValidateTarget(p.Namespace, p.PVC); err != nil {
		return err
	}
	since, err := ParseSince(p.Since)
	if err != nil || since <= 0 || since > MaxCapacitySince {
		return fmt.Errorf("%s 的 since 须在 0–%s 之间，收到 %q", MetricsVolumeSeries, MaxCapacitySince, p.Since)
	}
	if p.StepSeconds < 60 || p.StepSeconds%60 != 0 {
		return fmt.Errorf("%s 的 step_seconds 须是 60 的整数倍，收到 %d", MetricsVolumeSeries, p.StepSeconds)
	}
	if since/(time.Duration(p.StepSeconds)*time.Second) > MaxVolumeSeriesBuckets {
		return fmt.Errorf("%s 最多 %d 格", MetricsVolumeSeries, MaxVolumeSeriesBuckets)
	}
	return nil
}

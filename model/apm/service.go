// service.go 服务级与接口级的聚合统计：服务、它的工作负载、接口、HTTP 状态码、数据库操作。

package apm

import "time"

// ============================================================
// APMService — 服务级聚合统计
// ============================================================

type APMService struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	// Environment 环境（deployment.environment.name，旧名 deployment.environment）；空串 = 未标环境。
	// 一行 =（命名空间，服务名，环境）：同一个服务在几个环境里有数据时是几行；旧版 Agent 不分环境
	Environment string `json:"environment,omitempty"`
	// Workload 这个服务的 Pod 所属的 Deployment（采集器 k8sattributes 打的 k8s.deployment.name）；没打时为空
	Workload string `json:"workload,omitempty"`
	// K8s 落点（数据自己带的 k8s.*，与服务的命名空间是两回事）；旧版 Agent 不带
	K8sNamespace string `json:"k8sNamespace,omitempty"` // k8s.namespace.name
	// WorkloadKind / WorkloadName 资源属性标的工作负载（Deployment / StatefulSet / DaemonSet 有哪个用哪个）
	WorkloadKind string `json:"workloadKind,omitempty"`
	WorkloadName string `json:"workloadName,omitempty"`
	// Pod 这个服务的任一个 Pod（k8s.pod.name）：没标工作负载时按 Pod 的所有者认
	Pod string `json:"pod,omitempty"`
	// Machines 跑在不在 K8s 里的哪几台机器上（登记的名字，按名字排）；集群里的服务没有
	Machines []string `json:"machines,omitempty"`
	// SpanCount / ErrorCount 收到的个数：应用只送一部分链路时比真的少，判断「够不够多、是不是碰巧」用它；
	// 给人看的用 EstimatedRequests / EstimatedErrors。RPS 已经按比例乘回去了
	SpanCount     int64   `json:"spanCount"`
	ErrorCount    int64   `json:"errorCount"`
	SuccessRate   float64 `json:"successRate"`
	AvgDurationMs float64 `json:"avgDurationMs"`
	P50Ms         float64 `json:"p50Ms"`
	P95Ms         float64 `json:"p95Ms"`
	P99Ms         float64 `json:"p99Ms"`
	RPS           float64 `json:"rps"`
	// Weight 平均收到一个抵几个请求（采样的比例从链路里认出来的，见 SpanWeight）；没有采样、认不出、旧版 Station 不带（0）
	Weight float64 `json:"weight,omitempty"`
	// LatestSpanUnixNano 窗口里这个服务最新一个服务端 span 的时间（Unix 纳秒）。
	// 两次读到的这个时间相同 = 这期间没有新请求，统计是同一批请求的；旧版 Agent 不带（0）
	LatestSpanUnixNano int64 `json:"latestSpanUnixNano,omitempty"`
	// LatestSlowUnixNano 窗口里这个服务最近一个慢请求（服务端 span 的耗时超过 HighP99LatencyMs）的时间（Unix 纳秒）。
	// 0 = 窗口里没有慢请求，或旧版 Agent 不带；P99 超过同一条线时窗口里一定有慢请求，那时的 0 只能是旧版 Agent
	LatestSlowUnixNano int64 `json:"latestSlowUnixNano,omitempty"`
	// Minutes 窗口里每一分钟自己的数，从早到晚，没有请求的分钟不在里面；最早与最近的一分钟都可能不满。
	// 只有快照里请求最多的 MaxMinuteServices 个服务带；旧版 Agent 不带。另外上报（cluster.ServiceMinutes），不随这一行给页面
	Minutes []MinuteStats `json:"-"`
	// Repeated 接收方自己判定、不随数据传：这一行与上一次收到的是同一批请求（最新 span 时间没往前走）。
	// 照样给页面显示，但不当新读数学基线、推进状态机、进时序
	Repeated bool `json:"-"`
	// NewErrors 接收方自己判定、不随数据传：这一行是新读数，且窗口里的失败数比上一次读到的多。
	// 窗口里的失败只会因为新请求进来而变多（旧的移出只会变少），所以多了 = 两次读数之间至少来了一个新的失败；
	// 旧的移出与新的进来同时发生、数没变时认不出（只会少认，不会多认）。上一次没读到这个服务（主控刚启动、服务刚出现）时不认
	NewErrors bool `json:"-"`
	// SlowRepeated 接收方自己判定、不随数据传：窗口里有慢请求，但最近一个与上一次读到的是同一个（期间没有新的慢请求，
	// 新来的都是快请求，或没有新请求）。旧版 Agent 不带慢请求时间，恒为 false
	SlowRepeated bool `json:"-"`
}

// HighP99LatencyMs 服务 P99 超过这么多毫秒算高延迟（正好等于不算）；一个请求算不算慢用同一条线
// （Agent 查最近一个慢请求的时间，主控判 P99 过线）
const HighP99LatencyMs = 5000

// ServiceRef 一行服务数据是谁：（命名空间，服务名，环境）。用作按行聚合、对行的键（曲线、接口统计、服务清单）；
// AIOps 的服务实体键另由主控拼（环境进实体键之前，同一个命名空间与服务名的几个环境仍是一个实体）
type ServiceRef struct {
	Namespace   string
	Name        string
	Environment string
}

// Ref 这一行的（命名空间，服务名，环境）
func (s *APMService) Ref() ServiceRef {
	return ServiceRef{Namespace: s.Namespace, Name: s.Name, Environment: s.Environment}
}

// FreshServices 去掉与上一次是同一批请求的行（Repeated），其余原样
func FreshServices(rows []APMService) []APMService {
	if len(rows) == 0 {
		return rows
	}
	out := make([]APMService, 0, len(rows))
	for _, r := range rows {
		if !r.Repeated {
			out = append(out, r)
		}
	}
	return out
}

// MaxServiceNameLen 服务名按 OTel 可以任意长，超过这么多字节的不登记、不落库：它是库里的键，有的数据库限长
const MaxServiceNameLen = 255

// MaxEnvironmentNameLen 环境名（deployment.environment）同样任意长，超过这么多字节的不登记、不落库。
// 比服务名短：它与集群、命名空间、服务一起做主键，几个加起来有上限
const MaxEnvironmentNameLen = 128

// ServiceWorkloadWindow 「最近见过」的长度：Agent 记这么久没见过的服务名就忘；
// 一个工作负载有几个链路名时，这段时间里见过的优先
const ServiceWorkloadWindow = 7 * 24 * time.Hour

// ServiceWorkload 链路里的一个服务名与采集器给它标的 Deployment（k8s.deployment.name）。
// Agent 记下最近 7 天见过的（启动时查一次 7 天，之后每轮从最近 15 分钟的服务列表补），随快照上报；
// Master 收到快照时补上自己记下的（Deployment 还在就一直记着，Agent 忘了的也在）：
// 服务闲下来、不在最近 15 分钟的服务列表里时，服务名对应规则照样认得出它的工作负载
type ServiceWorkload struct {
	Namespace string `json:"namespace"`
	Service   string `json:"service"`
	// Environment 服务的环境（没报为空串；旧版 Agent 不分环境，也为空串）
	Environment string `json:"environment,omitempty"`
	// K8sNamespace Deployment 所在的 K8s 命名空间（数据带的 k8s.namespace.name）；旧版 Agent 与没带时为空串，按服务的命名空间认
	K8sNamespace string    `json:"k8sNamespace,omitempty"`
	Workload     string    `json:"workload"`
	LastSeen     time.Time `json:"lastSeen"` // 最近一次在链路里见到（UTC）
}

// PlacementNamespace Deployment 所在的 K8s 命名空间：数据带了用它，没带时按服务的命名空间（OTel 的默认取法）
func (w ServiceWorkload) PlacementNamespace() string {
	if w.K8sNamespace != "" {
		return w.K8sNamespace
	}
	return w.Namespace
}

// ============================================================
// OperationStats — 操作级聚合统计（按服务与操作名，操作名规则见 OperationOf）
// ============================================================

// ServiceScope 按服务筛时再按哪个命名空间、哪个环境：Namespace 为空 = 不分命名空间；
// Env 为 nil = 全部环境，指向空串 = 只要没报环境的（未标环境）
type ServiceScope struct {
	Namespace string
	Env       *string
	// EnvGroup 只要这一组环境的（EnvGroupOf）；空 = 不按组筛
	EnvGroup string
}

// Matches 一行（命名空间，环境）在不在这个范围里。行的命名空间为空（旧版 Agent 不带）时不按命名空间筛
func (s ServiceScope) Matches(namespace, env string) bool {
	if s.Namespace != "" && namespace != "" && namespace != s.Namespace {
		return false
	}
	if s.EnvGroup != "" && EnvGroupOf(namespace, env) != s.EnvGroup {
		return false
	}
	return s.Env == nil || *s.Env == env
}

// OperationsOf 一个服务（服务名 + 范围）的接口统计。旧版 Agent 的行不带命名空间，按服务名认（与以前一样）
func OperationsOf(ops []OperationStats, service string, scope ServiceScope) []OperationStats {
	var out []OperationStats
	for _, o := range ops {
		if o.ServiceName == service && scope.Matches(o.Namespace, o.Environment) {
			out = append(out, o)
		}
	}
	return out
}

// OperationStats 操作级聚合统计（Kibana 模式：后端 GROUP BY，前端直接展示）
type OperationStats struct {
	ServiceName string `json:"serviceName"`
	// Namespace / Environment 这一行是哪个命名空间、哪个环境里的服务（与 APMService 同一种取法）；旧版 Agent 不带（只按服务名分）
	Namespace     string  `json:"namespace,omitempty"`
	Environment   string  `json:"environment,omitempty"`
	OperationName string  `json:"operationName"` // 操作名（OperationOf）
	SpanCount     int64   `json:"spanCount"`     // 收到的个数，与 APMService 同
	ErrorCount    int64   `json:"errorCount"`
	SuccessRate   float64 `json:"successRate"` // 0-1
	AvgDurationMs float64 `json:"avgDurationMs"`
	P50Ms         float64 `json:"p50Ms"`
	P95Ms         float64 `json:"p95Ms"`
	P99Ms         float64 `json:"p99Ms"`
	RPS           float64 `json:"rps"`
	Weight        float64 `json:"weight,omitempty"` // 与 APMService 同
}

// ============================================================
// HTTPStats — HTTP 状态码分布统计
// ============================================================

type HTTPStats struct {
	StatusCode int    `json:"statusCode"`
	Method     string `json:"method"`
	Operation  string `json:"operation"`
	Count      int64  `json:"count"`
}

// ============================================================
// DBOperationStats — 数据库操作统计
// ============================================================

type DBOperationStats struct {
	DBSystem  string  `json:"dbSystem"`
	DBName    string  `json:"dbName"`
	Operation string  `json:"operation"`
	Table     string  `json:"table"`
	CallCount int64   `json:"callCount"`
	AvgMs     float64 `json:"avgMs"`
	P99Ms     float64 `json:"p99Ms"`
	ErrorRate float64 `json:"errorRate"` // 比率（0-1）
}

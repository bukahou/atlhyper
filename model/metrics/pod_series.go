package metrics

// Pod 的资源曲线（kubelet 统计里 Pod 一级的用量）：Agent 按时间格聚合后交给 Master。
// 一个 Pod 的曲线与一个工作负载（所有 Pod）的曲线同一个形状：单个 Pod 时平均与最高相同、Pods 为 1。

// Pod 曲线可选的指标
const (
	PodMetricCPU    = "cpu"    // 核
	PodMetricMemory = "memory" // 字节（working set，与 OOM 判定同一口径）
)

// PodMetrics 可选指标的全集（参数校验与接口枚举用同一份）
var PodMetrics = []string{PodMetricCPU, PodMetricMemory}

// IsPodMetric 是不是可选的指标
func IsPodMetric(m string) bool {
	for _, v := range PodMetrics {
		if v == m {
			return true
		}
	}
	return false
}

// PodOwner 工作负载名下 Pod 的起名规则。K8s 控制器给 Pod 起名 = 控制器名 + "-" + 后缀：
// StatefulSet 的后缀是序号（Ordinal）；ReplicaSet（Deployment 名下）与 DaemonSet 的后缀是 5 位随机串。
// 按名字认而不是按当前的 Pod 清单认：时间范围里被替换掉的 Pod（发布、驱逐）也要算进去。
type PodOwner struct {
	Name    string `json:"name"`
	Ordinal bool   `json:"ordinal,omitempty"`
}

// Prefix 这个控制器名下 Pod 名字的前缀
func (o PodOwner) Prefix() string { return o.Name + "-" }

// PodSeriesPoint 一格：先取每个 Pod 在格内的平均，再在 Pod 之间取平均与最高
type PodSeriesPoint struct {
	At   string  `json:"at"` // 格的起点（UTC，RFC 3339）
	Avg  float64 `json:"avg"`
	Max  float64 `json:"max"`
	Pods int     `json:"pods"` // 这一格里有数据的 Pod 数
}

// PodSeries 一段时间里的曲线
type PodSeries struct {
	Metric      string           `json:"metric"`
	StepSeconds int              `json:"stepSeconds"`
	Points      []PodSeriesPoint `json:"points"` // 按时间排；没有数据的格不给
	// LastAt 时间范围里最后一个原始点的时间（UTC，RFC 3339）；一个点都没有时为空串
	LastAt string `json:"lastAt"`
	// Throttling 这段时间里各容器被限流的情况，只有 CPU 曲线带；查了、一个都没有是空数组。
	// null = 没有查：不是 CPU 曲线、旧版 Station，或这一次没查到（ThrottlingFailed）
	Throttling       []ContainerThrottling `json:"throttling"`
	ThrottlingFailed bool                  `json:"throttlingFailed,omitempty"`
}

// ContainerThrottling 一个 Pod 里的一个容器在一段时间里被限流的情况。
// K8s 按 100 毫秒一段给 CPU：一段里用完了上限那一份就停到下一段。没有设 CPU 上限的容器不在此列，它不会被限
type ContainerThrottling struct {
	Namespace string `json:"namespace"`
	Pod       string `json:"pod"`
	Container string `json:"container"`
	// Periods 一共过了几段（容器闲着的不数），ThrottledPeriods 其中几段被限过；容器一直闲着时两个都是 0
	Periods          float64 `json:"periods"`
	ThrottledPeriods float64 `json:"throttledPeriods"`
	// ThrottledSeconds 一共停了多久；几个线程一起停着时各算各的，可以比这段时间长
	ThrottledSeconds float64 `json:"throttledSeconds"`
}

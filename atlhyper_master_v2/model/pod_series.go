package model

// PodSeriesView 一个 Pod 或一个工作负载所有 Pod 的 CPU 或内存曲线
// （GET /api/v2/observe/metrics/pods/{namespace}/{name}/series、/workloads/{namespace}/{kind}/{name}/series）
type PodSeriesView struct {
	Metric string `json:"metric"` // cpu / memory
	Unit   string `json:"unit"`   // cores / bytes
	// Limit / Request 每个 Pod 的上限与申请量（各容器之和）；有容器没设时为 null（算不出整个 Pod 的）
	Limit       *float64           `json:"limit"`
	Request     *float64           `json:"request"`
	StepSeconds int                `json:"stepSeconds"`
	Points      []PodSeriesPoint   `json:"points"` // 按时间排；没有数据的格不给
	Freshness   PodSeriesFreshness `json:"freshness"`
	// Throttling 同一段时间里被限流的情况，只有 CPU 曲线有；null = 不是 CPU 曲线，或 Station 是旧版、不带这一项
	Throttling *PodThrottling `json:"throttling"`
}

// 被限流的情况有没有（PodThrottling.Status、ContainerThrottling.Status）
const (
	ThrottlingMeasured = "measured" // 有数
	ThrottlingNoLimit  = "no_limit" // 没有设 CPU 上限：不会被限
	ThrottlingNoData   = "no_data"  // 设了上限，这段时间没有采到：⛔ 不当成没有被限
	ThrottlingFailed   = "failed"   // 这一次没查到（查询失败），只用于整体
)

// 被限得有多厉害（Level），看被限得最多的那个 Pod
const (
	ThrottlingLevelNone = "none"
	ThrottlingLevelSome = "some"
	ThrottlingLevelHigh = "high"
)

const (
	// ThrottlingHighPct 到了这个比例算经常被限（kubernetes-mixin 的 CPUThrottlingHigh 同一个数）
	ThrottlingHighPct = 25.0
	// ThrottlingSomePct 不到这个比例当成没有被限
	ThrottlingSomePct = 1.0
)

// ThrottlingLevelOf 被限的时间段占百分之几 → 有多厉害
func ThrottlingLevelOf(pct float64) string {
	switch {
	case pct >= ThrottlingHighPct:
		return ThrottlingLevelHigh
	case pct >= ThrottlingSomePct:
		return ThrottlingLevelSome
	}
	return ThrottlingLevelNone
}

// PodThrottling 一个 Pod 或一个工作负载各容器被限流的情况。
// K8s 按 100 毫秒一段给 CPU：一段里用完了上限那一份就停到下一段，这一段算被限过
type PodThrottling struct {
	Status string `json:"status"`
	// Level 各容器里最厉害的；不是 measured 时为 null
	Level *string `json:"level"`
	// Containers 有数的在前、被限得多的在前，后面是没有上限的与没有采到的
	Containers []ContainerThrottling `json:"containers"`
}

// ContainerThrottling 一个容器：工作负载时是各 Pod 合起来的
type ContainerThrottling struct {
	Name   string  `json:"name"`
	Status string  `json:"status"` // measured / no_limit / no_data
	Level  *string `json:"level"`
	// Pct 被限过的时间段占百分之几（容器闲着的不数），各 Pod 合起来算；WorstPod 是占得最多的那个 Pod，WorstPct 是它的。没有数时都是 null
	Pct      *float64 `json:"pct"`
	WorstPod *string  `json:"worstPod"`
	WorstPct *float64 `json:"worstPct"`
	// StoppedSeconds 一共停了多久，各 Pod、各线程加起来，可以比这段时间长
	StoppedSeconds *float64 `json:"stoppedSeconds"`
}

// PodSeriesPoint 一格：先取每个 Pod 在格内的平均，再在 Pod 之间取平均（value）与最高（max）。单个 Pod 时两者相同
type PodSeriesPoint struct {
	At    string  `json:"at"` // 格的起点（UTC，RFC 3339）
	Value float64 `json:"value"`
	Max   float64 `json:"max"`
	// LimitRatio / MaxLimitRatio value 与 max 占上限的百分比（一位小数）；没有上限时为 null
	LimitRatio    *float64 `json:"limitRatio"`
	MaxLimitRatio *float64 `json:"maxLimitRatio"`
	Pods          int      `json:"pods"` // 这一格里有数据的 Pod 数
}

// PodSeriesFreshness 数据有多新：一个点都没有，或最后一个点离时间范围的终点太久，都算断（stale）
type PodSeriesFreshness struct {
	LastAt *string `json:"lastAt"` // 时间范围里最后一个原始点；没有为 null
	Stale  bool    `json:"stale"`
}

// Pod 曲线的单位
const (
	PodUnitCores = "cores"
	PodUnitBytes = "bytes"
)

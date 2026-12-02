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

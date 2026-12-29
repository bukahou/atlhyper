// hour_stats.go 按整点小时算好、可以相加的链路统计：长的时间范围由各小时合出来，不必每次把整段重扫一遍。
// Agent 按小时查，主控存下已经过去的小时。

package apm

// HourStatsScheme 统计的取法（分组键、失败与分位数的算法）的版本。取法变了要加一：主控按它认出旧取法存下的小时，重新算
const HourStatsScheme = 1

// 按小时的统计分几份，各是独立的查询；页面用到哪几份取哪几份
const (
	HourPartServices   = "services"   // 各服务（服务端的段）
	HourPartOperations = "operations" // 各服务的各接口
	HourPartCalls      = "calls"      // 服务之间的调用：被调方记的，与调用一侧记的
	HourPartCounts     = "counts"     // 每小时一共多少段（核对存下的小时还对不对）
)

// RequestStats 一组请求的可相加的统计
type RequestStats struct {
	Count  int64  `json:"n"`
	Errors int64  `json:"e,omitempty"`
	SumNs  uint64 `json:"d"`
	MinNs  uint64 `json:"lo"`
	MaxNs  uint64 `json:"hi"`
	// Latency 耗时分布（EncodeLatencyCounts 的写法）
	Latency []byte `json:"h"`
	// Estimated 按采样的比例估计一共几个（Count 是收到的）；没有采样时不带，见 Total
	Estimated float64 `json:"w,omitempty"`
}

// HourService 一个服务一小时的统计，与它的 K8s 落点（取这一小时里的任一行，字段含义同 APMService）
type HourService struct {
	Hour        int64  `json:"t"` // 整点，Unix 秒
	Name        string `json:"name"`
	Namespace   string `json:"ns,omitempty"`
	Environment string `json:"env,omitempty"`
	RequestStats
	Workload     string `json:"wl,omitempty"`
	K8sNamespace string `json:"kns,omitempty"`
	WorkloadRef  string `json:"ref,omitempty"` // 「种类/名字」，见 SplitWorkloadRef
	Pod          string `json:"pod,omitempty"`
	// LatestNs / LatestSlowNs 这一小时里最新一段、最近一个慢请求的时间（Unix 纳秒；没有慢请求为 0）
	LatestNs     int64 `json:"last"`
	LatestSlowNs int64 `json:"slow,omitempty"`
}

// HourOperation 一个接口一小时的统计
type HourOperation struct {
	Hour        int64  `json:"t"`
	Service     string `json:"name"`
	Namespace   string `json:"ns,omitempty"`
	Environment string `json:"env,omitempty"`
	Operation   string `json:"op"`
	RequestStats
}

// HourEdge 一条服务之间的调用一小时的统计：父段认调用方，数取被调方的段（Errors = 标了出错的段）
type HourEdge struct {
	Hour              int64  `json:"t"`
	SourceNamespace   string `json:"sns,omitempty"`
	Source            string `json:"src"`
	SourceEnvironment string `json:"senv,omitempty"`
	TargetNamespace   string `json:"tns,omitempty"`
	Target            string `json:"dst"`
	TargetEnvironment string `json:"tenv,omitempty"`
	RequestStats
}

// HourClientCall 调用一侧的一组一小时的统计（分组键见 ClientCallKey）。Errors = 不算调用方的问题的失败；ErrorSpans = 标了出错的段
type HourClientCall struct {
	Hour int64 `json:"t"`
	ClientCallKey
	RequestStats
	ErrorSpans int64 `json:"ea,omitempty"`
}

// HourCount 一小时一共多少段
type HourCount struct {
	Hour  int64 `json:"t"`
	Count int64 `json:"n"`
}

// HourStats 一次按小时查询的结果：要了哪几份就带哪几份
type HourStats struct {
	Scheme     int              `json:"scheme"`
	Services   []HourService    `json:"services,omitempty"`
	Operations []HourOperation  `json:"operations,omitempty"`
	Edges      []HourEdge       `json:"edges,omitempty"`
	Clients    []HourClientCall `json:"clients,omitempty"`
	Counts     []HourCount      `json:"counts,omitempty"`
	// Truncated 有一份的行数到了上限、后面的没有取到：这份结果不能拿来合（合出来会少）
	Truncated bool `json:"truncated,omitempty"`
}

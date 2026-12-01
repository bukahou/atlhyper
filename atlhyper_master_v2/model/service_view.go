// atlhyper_master_v2/model/service_view.go
// 新界面的服务列表（GET /api/v2/observe/services）：每行是前端可直接渲染的形态，按影响排序
package model

// 服务的状态代码（ViewStatus.Code）
const (
	ServiceSlow     = "slow"     // 自己有异常信号（延迟 / 错误率偏离基线）
	ServiceAffected = "affected" // 自己没有异常信号，风险是依赖传过来的
	ServiceOK       = "ok"
	ServiceUnknown  = "unknown" // AIOps 还没有这个服务的风险数据
)

// ServiceListView 服务列表
type ServiceListView struct {
	Items  []ServiceRow  `json:"items"`
	Facets ServiceFacets `json:"facets"`
}

// ServiceRow 一个服务（链路数据里的服务名；最近 15 分钟的数）
type ServiceRow struct {
	Name      string  `json:"name"`
	Namespace string  `json:"namespace"`
	RPS       float64 `json:"rps"`
	ErrorPct  float64 `json:"errorPct"` // 0–100
	P50Ms     float64 `json:"p50Ms"`
	P95Ms     float64 `json:"p95Ms"`
	P99Ms     float64 `json:"p99Ms"`
	// Pods 同名 K8s Service 后面的 Pod；没有同名 Service 或没有后端信息时为 null
	Pods   *ServicePods  `json:"pods"`
	Series ServiceSeries `json:"series"`
	Status ViewStatus    `json:"status"`
}

// ServiceSeries 最近 1 小时、每分钟一点（来自 Agent 的汇聚；没有时为空数组）
type ServiceSeries struct {
	RPS   []float64 `json:"rps"`
	P95Ms []float64 `json:"p95Ms"`
}

// ServiceFacets 列表顶上的筛选标签与个数
type ServiceFacets struct {
	Namespaces []NamespaceFacet `json:"namespaces"`
}

// NamespaceFacet 一个命名空间里有几个服务
type NamespaceFacet struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

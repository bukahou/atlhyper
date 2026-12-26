// probe_catalog.go 外部探测的统一名：Agent 发出（service/probe）与查询（probe*.go）只认这里。
//
// 指标名对齐采集器自带的拨测接收器（httpcheck）与证书检查接收器（tlscheck）的叫法，
// 将来换成采集器探测时查询不用改；属性名取 OpenTelemetry 的语义约定（server.address、url.path、error.type）。
// 与 httpcheck 接收器的差别：失败原因放 error.type（类别代码），不放给人看的错误文字（G1）；
// 每次探测在 httpcheck.status 上只记一条（收到的那个状态码类别），查询按它数次数。
package query

import "AtlHyper/model_v3/apm"

// ProbeServiceName 探测指标的 service.name（ClickHouse 的 ServiceName 列是主键的第一列，查询都带上它）
const ProbeServiceName = "atlhyper-probe"

// 探测指标
const (
	ProbeMetricDuration = "httpcheck.duration" // 毫秒；phase 区分 dns / connect / tls / ttfb / total
	ProbeMetricStatus   = "httpcheck.status"   // 每次探测一条：收到的状态码与类别，没收到回应时带 error.type
	ProbeMetricError    = "httpcheck.error"    // 没收到回应的次数（按 error.type）
	ProbeMetricCertLeft = "tlscheck.time_left" // 证书还剩多少秒
)

// 探测指标的属性
const (
	ProbeAttrHost        = "server.address"    // 域名
	ProbeAttrPath        = "url.path"          // 打开的路径
	ProbeAttrScheme      = "url.scheme"        // https / http；改版前的 Agent 不带（只打 https）
	ProbeAttrPhase       = "phase"             // httpcheck.duration 的段
	ProbeAttrStatusCode  = "http.status_code"  // 如 "200"；没收到回应为空
	ProbeAttrStatusClass = "http.status_class" // 如 "2xx"；没收到回应为空
	ProbeAttrErrorType   = "error.type"        // 没收到回应的类别（model_v3/probe 的 Error* 常量）；收到回应为空
	ProbeAttrCertTarget  = "tlscheck.target"   // 证书属于哪个域名
	// 回应头（OpenTelemetry 语义约定 http.response.header.<名字>）：收到回应的那次才带这两项（回应里没有这个头时为空串），
	// 没收到回应、或改版前的 Agent 发的不带 —— 读时据此分清「回应里没有」与「没记下」
	ProbeAttrServer      = "http.response.header.server"       // Server 头，截短
	ProbeAttrContentType = "http.response.header.content-type" // 媒体类型（不含参数），截短
)

// ProbeResourceCluster 资源属性：哪个集群的 Agent 发的（页面按集群看；SLO 扣除不分集群）。
// 写标准的 k8s.cluster.name；读时旧名 atlhyper.cluster_id 也认（改版前写的数据，保留期过了自然没有）
var ProbeResourceCluster = apm.ResourceAttr{SpanAttr: apm.SpanAttr{Name: apm.ResAttrK8sCluster.Name, Legacy: []string{"atlhyper.cluster_id"}}}

// 耗时的段
const (
	ProbePhaseDNS     = "dns"
	ProbePhaseConnect = "connect"
	ProbePhaseTLS     = "tls"
	ProbePhaseTTFB    = "ttfb"
	ProbePhaseTotal   = "total"
)

// ProbeMetrics 探测发出的全部指标（契约自检按它核对采集到了没有）
var ProbeMetrics = []string{ProbeMetricDuration, ProbeMetricStatus, ProbeMetricCertLeft}

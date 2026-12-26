// atlhyper_master_v2/model/service_view.go
// 新界面的服务列表（GET /api/v2/observe/services）：每行是前端可直接渲染的形态，按影响排序
package model

import "sort"

// 服务的状态代码（ViewStatus.Code）
const (
	ServiceSlow     = "slow"     // 自己有异常信号（延迟 / 错误率偏离基线）
	ServiceAffected = "affected" // 自己没有异常信号，风险是依赖传过来的
	ServiceOK       = "ok"
	ServiceUnknown  = "unknown" // AIOps 还没有这个服务的风险数据
)

// 依赖图入口（域名）节点的状态代码：最近 5 分钟这个域名的错误率与 P95 对它的 SLO 目标；
// 达标为 ServiceOK，这 5 分钟没有请求或目标没读到为 ServiceUnknown
const (
	EntryErrorsOverTarget = "errors_over_target" // 错误率超过目标（可用性低于目标）
	EntrySlowOverTarget   = "slow_over_target"   // 错误率在目标内，P95 超过目标
)

// ServiceListView 服务列表
type ServiceListView struct {
	// Items 链路数据里的服务，按影响排序
	Items []ServiceRow `json:"items"`
	// Untraced 没有链路数据的服务：带选择器、链路里没有的 K8s Service，背后是同一个工作负载的并成一行，按命名空间、名字排序
	Untraced []ServiceRow `json:"untraced"`
	// Facets 只数 Items
	Facets ServiceFacets `json:"facets"`
	// SeriesStepSeconds 每行迷你曲线每点覆盖多长（秒）
	SeriesStepSeconds int64 `json:"seriesStepSeconds"`
	// Window 数与曲线取的哪段时间；终点是数据的时刻（同一份结果会共用一小段时间），不是请求的时刻
	Window DataWindow `json:"window"`
}

// ServiceRow 一个服务：链路数据里的服务，或带选择器的 K8s Service（最近 15 分钟的数）
type ServiceRow struct {
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	// Environment 环境（deployment.environment.name，旧名 deployment.environment）；空串 = 未标环境。
	// 同一个服务在几个环境里有数据时列表上是几行；没有链路数据的服务为空串
	Environment string `json:"environment"`
	// DistinguishBy 列表里有同名的服务时这一行靠什么分开（DistinguishSameNames：environment / namespace / both）；
	// 名字唯一、没有链路数据的为空串
	DistinguishBy string `json:"distinguishBy"`
	// Traced 所选时段里有没有链路数据；没有时请求量、错误率、延迟都是 0（不是真的 0，页面不显示），曲线为空
	Traced   bool    `json:"traced"`
	RPS      float64 `json:"rps"`
	ErrorPct float64 `json:"errorPct"` // 0–100
	P50Ms    float64 `json:"p50Ms"`
	P95Ms    float64 `json:"p95Ms"`
	P99Ms    float64 `json:"p99Ms"`
	// Pods 服务的 Pod（按 serviceresolve.Resolver.ResolveServiceEnv 认，有环境时只看这个环境）；认不出时为 null
	Pods *ServicePods `json:"pods"`
	// K8s 服务对到的 K8s 对象（落点，与服务的命名空间是两回事）；没对上 K8s 对象时为 null
	K8s    *ServiceK8sRef `json:"k8s"`
	Series ServiceSeries  `json:"series"`
	Status ViewStatus     `json:"status"`
	// IncidentID 它是某起进行中事件的源头时为那起事件的编号（列表上标「源头」），否则为空串
	IncidentID string `json:"incidentId"`
	// AlsoServices 没有链路数据的服务按背后的工作负载并成一行时，同一个工作负载的其它 K8s Service（按名字排）；
	// 没有并的、链路里的服务为空数组
	AlsoServices []string `json:"alsoServices"`
}

// ServiceK8sRef 服务对到的 K8s 对象：在哪个 K8s 命名空间、哪个工作负载，按哪一步认出
type ServiceK8sRef struct {
	Namespace string `json:"namespace"`
	// Kind Deployment / StatefulSet / DaemonSet；Workload 是它在 K8s 里的名字。Pod 不全属于同一个工作负载时两者为空串
	Kind     string `json:"kind"`
	Workload string `json:"workload"`
	// Basis pod（数据带的 Pod 按所有者认）/ workload（数据带的工作负载名）/ name（同名 K8s Service 或工作负载）
	Basis string `json:"basis"`
}

// ServiceSeries 与列表同一个时间窗的分桶曲线（约 30 点，桶长见 ServiceListView.SeriesStepSeconds；没有时为空数组）
type ServiceSeries struct {
	RPS   []float64 `json:"rps"`
	P95Ms []float64 `json:"p95Ms"`
}

// ServiceFacets 列表顶上的筛选标签与个数
type ServiceFacets struct {
	// Namespaces 只数所选环境里的行（没选环境时数全部）
	Namespaces []NamespaceFacet `json:"namespaces"`
	// Environments 全部行按环境数（name 为空串 = 未标环境），按个数从多到少、同数按名字，未标环境排最后
	Environments []EnvironmentFacet `json:"environments"`
}

// EnvironmentFacet 一个环境里有几行服务
type EnvironmentFacet struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// EnvironmentFacetsOf 各环境几个：按个数从多到少、同数按名字，未标环境（空串）排最后
func EnvironmentFacetsOf(count map[string]int) []EnvironmentFacet {
	out := make([]EnvironmentFacet, 0, len(count))
	for name, n := range count {
		out = append(out, EnvironmentFacet{Name: name, Count: n})
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if (a.Name == "") != (b.Name == "") {
			return b.Name == ""
		}
		if a.Count != b.Count {
			return a.Count > b.Count
		}
		return a.Name < b.Name
	})
	return out
}

// ServiceEnvironment 这个服务在所选时段里有数据的一个环境（name 为空串 = 未标环境）；current = 详情显示的是它
type ServiceEnvironment struct {
	Name    string `json:"name"`
	Current bool   `json:"current"`
}

// NamespaceFacet 一个命名空间里有几个服务
type NamespaceFacet struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// ServiceNameRef 一个服务的命名空间与名字
type ServiceNameRef struct {
	Namespace string `json:"namespace"`
	Name      string `json:"name"`
}

// ServiceDetailView 一个服务的详情（GET /api/v2/observe/services/{namespace}/{name}）
type ServiceDetailView struct {
	// Service 链路里的那个服务（命名空间、名字、环境都是链路里的）；对不上链路里任何服务的 K8s Service 是它自己
	Service ServiceRow `json:"service"`
	// ViaK8sService 请求里给的是 K8s Service 名、它在链路里叫别的名字时，请求里的那个名字；本来就是链路名时为 null
	ViaK8sService *ServiceNameRef `json:"viaK8sService"`
	// SeenInTraces 链路里有没有这个服务（服务清单，或最近见过的对应里有）。它为 true 而 service.traced 为 false
	// = 有链路数据，只是所选时段里没有请求（或要先选环境）；两者都为 false = 没有链路数据
	SeenInTraces bool `json:"seenInTraces"`
	// Window 链路那几部分（统计、曲线、接口、上下游）取的哪段时间；终点是数据的时刻
	Window DataWindow `json:"window"`
	// Environments 同一个（命名空间，服务名）在所选时段里有数据的环境（按名字排，未标环境排最后；请求里指定了、但这段时间没有数据的也列上）
	Environments []ServiceEnvironment `json:"environments"`
	// EnvironmentRequired 没指定环境而这个服务有几个环境：链路那几部分（统计、曲线、接口）不合在一起算、为空，页面先让人选环境
	EnvironmentRequired bool `json:"environmentRequired"`
	// Workload 服务的 Deployment / StatefulSet / DaemonSet（按 serviceresolve.Resolver.ResolveService 认，Name 是 K8s 里的名字）；认不出时为 null
	Workload *ServiceWorkload    `json:"workload"`
	Series   ServiceDetailSeries `json:"series"`
	// Operations 接口，按 P95 从慢到快
	Operations []ServiceOperation `json:"operations"`
	// Callers 谁调用它（按每秒调用数）；Callees 它调用谁（按时间占比）
	Callers []ServiceCall `json:"callers"`
	Callees []ServiceCall `json:"callees"`
	// CalleesUnresolved 它调用的、认不出是哪个服务的对端（不在 callees 里）
	CalleesUnresolved ServiceCallsUnresolved `json:"calleesUnresolved"`
	// CallsTruncated 调用一侧的聚合这一轮到了行数上限，调用少的那些没有取到
	CallsTruncated bool `json:"callsTruncated"`
	// Events 工作负载、它的 ReplicaSet 与 Pod 的 K8s 事件，新的在前
	Events []EventLog `json:"events"`
	// Abnormal 概览「不正常的指标」：引擎按基线判出的异常（值已换成显示单位）；没有时为空数组
	Abnormal []ServiceAbnormalMetric `json:"abnormal"`
	// Ranges 每项有基线的指标平时的范围（不只异常的），按指标名排序
	Ranges []ServiceMetricRange `json:"ranges"`
	// EntryHosts 转到这个服务的对外入口（域名，排序；与目标线同一套对应规则）；不是入口背后的服务时为空数组
	EntryHosts []string `json:"entryHosts"`
	// LatencyTarget 延迟图的目标线：转到它的对外域名里最紧的 P95 目标（与 SLO 页同一套取法）；没有域名转到它时为 null
	LatencyTarget *ServiceLatencyTarget `json:"latencyTarget"`
	// Usage 「自己的资源」：Pod 现在的 CPU 与内存占上限的比例
	Usage ServiceUsage `json:"usage"`
}

// ServiceAbnormalMetric 一项不正常的指标：现在的值与平时的值（基线），unit 为 pct / ms / rps / count
type ServiceAbnormalMetric struct {
	Metric   string  `json:"metric"` // 引擎的指标名（如 apm_error_rate、apm_p99_latency），前端按语言文件写成话
	Unit     string  `json:"unit"`
	Current  float64 `json:"current"`
	Baseline float64 `json:"baseline"`
}

// ServiceMetricRange 一项指标平时的范围：基线 ± 3σ（与引擎判异常同一个阈值），已换成显示单位，下限不低于 0
type ServiceMetricRange struct {
	Metric   string  `json:"metric"`
	Unit     string  `json:"unit"`
	Baseline float64 `json:"baseline"`
	Low      float64 `json:"low"`
	High     float64 `json:"high"`
	// Learning 点数还不够（前 LearnAfter 个点只学习不判异常），范围仅供参考
	Learning   bool  `json:"learning"`
	Samples    int64 `json:"samples"`
	LearnAfter int   `json:"learnAfter"`
}

// ServiceLatencyTarget 服务的延迟目标与它来自哪个域名
type ServiceLatencyTarget struct {
	Host  string  `json:"host"`
	P95Ms float64 `json:"p95Ms"`
}

// ServiceDetailSeries 与详情同一个时间窗的分桶曲线，每点是那一桶里的请求（At 是 UTC 的 RFC 3339，桶的起点；桶长 StepSeconds）
type ServiceDetailSeries struct {
	StepSeconds int64     `json:"stepSeconds"`
	At          []string  `json:"at"`
	RPS         []float64 `json:"rps"`
	ErrorPct    []float64 `json:"errorPct"`
	P50Ms       []float64 `json:"p50Ms"`
	P95Ms       []float64 `json:"p95Ms"`
	P99Ms       []float64 `json:"p99Ms"`
	// P99Band 延迟图上 P99 平时的范围（基线里只有 P99）；冷启动时 Learning（页面不画带）；没有基线时为 null
	P99Band *ServiceMetricRange `json:"p99Band"`
}

// ServiceUsage 这个服务的 Pod 现在的用量占上限的比例（快照里的 metrics-server 用量，按服务名对应规则认 Pod）
type ServiceUsage struct {
	// CPU / Memory 占上限最高的那个 Pod；没有 Pod 同时有用量和上限时为 null
	CPU    *ServiceUsageTop `json:"cpu"`
	Memory *ServiceUsageTop `json:"memory"`
	// TightPct 用到上限的这个百分比算顶着上限（与容量页「顶着上限」同一个线）
	TightPct float64 `json:"tightPct"`
}

// ServiceUsageTop 占上限最高的 Pod 与占比（一位小数）
type ServiceUsageTop struct {
	Pod string  `json:"pod"`
	Pct float64 `json:"pct"`
}

// ServiceWorkload 服务背后的工作负载（配置页签用）
type ServiceWorkload struct {
	Kind string `json:"kind"` // deployment / statefulset / daemonset
	Name string `json:"name"`
	// Entity 它的变更对象键（落点的 K8s 命名空间/类型/名字，与服务的命名空间是两回事）：页面按它取最近的变更
	Entity     string                 `json:"entity"`
	Ready      int32                  `json:"ready"`
	Desired    int32                  `json:"desired"`
	Containers []ServiceContainerSpec `json:"containers"`
	ConfigMaps []string               `json:"configMaps"` // 挂载或引用的 ConfigMap 名字
	EnvCount   int                    `json:"envCount"`
}

// ServiceContainerSpec 一个容器的镜像与资源申请 / 上限（K8s 的写法，如 200m、512Mi；没写为空串）
type ServiceContainerSpec struct {
	Name          string `json:"name"`
	Image         string `json:"image"`
	CPURequest    string `json:"cpuRequest"`
	CPULimit      string `json:"cpuLimit"`
	MemoryRequest string `json:"memoryRequest"`
	MemoryLimit   string `json:"memoryLimit"`
	// Envs 环境变量：字面值没有 workload.env.read 时由网关剥掉并标 valueHidden；引用（valueFrom）照给
	Envs []DetailEnv `json:"envs"`
	// EnvFromSecrets 用 envFrom 整份引用的 Secret 的名字（去重，按出现顺序）：它们的键名就是环境变量名，
	// 只给能看 Secret 的人，这里不展开、不算进 EnvCount；没有为空数组
	EnvFromSecrets []string `json:"envFromSecrets"`
}

// ServiceOperation 一个接口（最近 15 分钟）
type ServiceOperation struct {
	Name     string  `json:"name"`
	RPS      float64 `json:"rps"`
	ErrorPct float64 `json:"errorPct"`
	P50Ms    float64 `json:"p50Ms"`
	P95Ms    float64 `json:"p95Ms"`
	P99Ms    float64 `json:"p99Ms"`
}

// ServiceCall 一条调用关系的另一端
type ServiceCall struct {
	Name      string  `json:"name"`
	Namespace string  `json:"namespace"` // 数据库等非服务节点为空串
	Type      string  `json:"type"`      // service / database
	RPS       float64 `json:"rps"`
	AvgMs     float64 `json:"avgMs"`
	ErrorPct  float64 `json:"errorPct"`
	P95Ms     float64 `json:"p95Ms"`
	MaxMs     float64 `json:"-"` // 最慢的一次，只给 AI 的服务详情用（不进页面接口）；没有这个数时为 0
	// TimeSharePct 只有 callees 有意义：它处理请求的时间里花在这个下游上的占比（0–100）
	TimeSharePct float64 `json:"timeSharePct"`
	// Basis 上面几个数按谁的记录算：CallBasisCaller（调用方记的出站段）/ CallBasisCallee（只有被调方记的，调用失败可能漏算）
	Basis string `json:"basis"`
	// CalleeCalls 被调方自己记到的这条调用的次数（Basis 为 caller、被调方有链路数据时才有；被调方一次都没记到时为 0）；没有可对照的记录时为 null
	CalleeCalls *int64 `json:"calleeCalls"`
	// CalleeErrorPct / CalleeP95Ms 被调方自己记的错误率与 P95；CalleeCalls 为 null 或 0 时为 null
	CalleeErrorPct *float64 `json:"calleeErrorPct"`
	CalleeP95Ms    *float64 `json:"calleeP95Ms"`
	// Mismatch 两边对不上时的说法码（CallMismatch*）；对得上或没法对照时为空串
	Mismatch string `json:"mismatch"`
}

// 一条调用边的数按谁的记录算
const (
	CallBasisCaller = "caller" // 调用方自己记的出站段（被调方连不上、回包丢了也算失败）
	CallBasisCallee = "callee" // 只有被调方记的（旧版 Agent，或调用方没有带对端的出站段）
)

// 调用方与被调方的记录对不上时的说法码（callgraph 判，页面只按码取说法）
const (
	CallMismatchNotReached   = "not_reached"   // 调用方失败多、被调方几乎没有记录：请求可能没到被调方
	CallMismatchResponseLost = "response_lost" // 被调方记到了、多数成功，调用方却失败：回包可能没回来
)

// 判对不上的门槛：调用方失败够多（CallFailing），且被调方记的失败不到调用方的 CallMismatchRatio；
// 再按被调方记到的次数是否不到调用方的 CallMismatchRatio 分成没到被调方 / 回包没回来
const (
	CallMismatchMinFailures = 5
	CallMismatchRatio       = 0.5
)

// CallErrorWarnRate 一条调用的错误率（0–1）到这个比例才算有问题：几万次里失败几次，次数够了比例却极低，不算
const CallErrorWarnRate = 0.01

// CallFailing 一条调用（或一个入口的请求）失败够多：失败至少 CallMismatchMinFailures 次且错误率（0–1）至少 CallErrorWarnRate。
// 依赖图的线与数据库方块、服务详情里「两边对不上」的说明、故障链依赖行的色调、事件的被连带对象（调用方、入口）都按它判
func CallFailing(failures int64, errorRate float64) bool {
	return failures >= CallMismatchMinFailures && errorRate >= CallErrorWarnRate
}

// ServiceCallsUnresolved 它调用的、认不出是哪个服务的对端（主机不是 K8s Service 的 DNS 形态、快照里没有那个 Service、只有 IP，
// 或出站段上没写对端）：这些调用不在 callees 里，只给个数
type ServiceCallsUnresolved struct {
	Peers    int     `json:"peers"`
	Calls    int64   `json:"calls"`
	ErrorPct float64 `json:"errorPct"`
}

// 依赖图的层（从左到右）
const (
	MapTierEntry = "entry" // 对外的入口（Ingress 的域名）
	MapTierEdge  = "edge"  // 入口直接转给的服务（网关与前端）
	MapTierApp   = "app"   // 其余服务
	MapTierData  = "data"  // 数据库
)

// ServiceMapView 依赖图（GET /api/v2/observe/services/map）
type ServiceMapView struct {
	Nodes []ServiceMapNode `json:"nodes"`
	Edges []ServiceMapEdge `json:"edges"`
	// Hosts 按 K8s 节点归组的服务（「显示所在节点」用）：有异常的服务多的节点在前
	Hosts []ServiceMapHost `json:"hosts"`
	// IdleAfterSeconds 服务之间的调用多久没见到算最近没调用（aiops.CallsIdleAfter），图例用
	IdleAfterSeconds int `json:"idleAfterSeconds"`
	// EntryWindowSeconds 入口的状态按最近多长一段的错误率与 P95 判（slo.IngressRecentWindow），入口的说明用
	EntryWindowSeconds int `json:"entryWindowSeconds"`
	// Window 图上的数取的哪段时间；终点是数据的时刻
	Window DataWindow `json:"window"`
}

// ServiceMapHost 一个 K8s 节点与跑在它上面的服务
type ServiceMapHost struct {
	Node       string   `json:"node"`
	ServiceIDs []string `json:"serviceIds"` // 方块的 id
	Troubled   int      `json:"troubled"`   // 其中状态不是正常（warn / crit）的个数
}

// ServiceMapNode 一个方块
type ServiceMapNode struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"` // entry / service / database
	Tier      string `json:"tier"`
	Name      string `json:"name"`
	Namespace string `json:"namespace"` // 入口与数据库为空串
	// Environment 服务节点的环境（同一个命名空间与服务名几个环境是几个节点）；空串 = 未标环境，入口与数据库为空串
	Environment string `json:"environment"`
	// DistinguishBy 图上有同名的服务方块时这一块靠什么分开（DistinguishSameNames）；名字唯一、入口与数据库为空串
	DistinguishBy string `json:"distinguishBy"`
	// 入口没有链路统计，三个数为 0（入口的状态另按 SLO 目标判，见 EntryErrorsOverTarget）
	RPS      float64    `json:"rps"`
	ErrorPct float64    `json:"errorPct"`
	P95Ms    float64    `json:"p95Ms"`
	Status   ViewStatus `json:"status"`
	// IncidentID 它是某起进行中事件的源头时为那起事件的编号，否则为空串
	IncidentID string `json:"incidentId"`
	// NodeNames 服务的 Pod 落在哪些 K8s 节点（按 Service 选择器认 Pod，排序）；入口、数据库、对不上 Service 的为空数组
	NodeNames []string `json:"nodeNames"`
	// Depth 业务层（tier = app）排在第几列，从 1 起：按调用关系的最长链分层（只算业务服务之间的调用，成环的边不算），
	// 最多 4 列；其余层为 0
	Depth int `json:"depth"`
	// RandomDatabase 数据库的库名是程序随机起的（一个 UUID）时，给人看的写法用它；其余没有
	RandomDatabase *RandomDatabase `json:"randomDatabase,omitempty"`
}

// RandomDatabase 库名是随机起的数据库：是哪种数据库、编号的前 8 位
type RandomDatabase struct {
	System string `json:"system"`
	Short  string `json:"short"`
}

// ServiceMapEdge 一条调用（入口 → 服务的边只有 source / target）
type ServiceMapEdge struct {
	Source       string  `json:"source"`
	Target       string  `json:"target"`
	RPS          float64 `json:"rps"`
	TimeSharePct float64 `json:"timeSharePct"`
	// Tone 目标自己有异常信号时取目标的颜色（这条线要亮），否则为 ok
	Tone Tone `json:"tone"`
	// OnIncidentPath 从入口一路调到某起进行中事件的源头的那几条线（出事的那条路径）
	OnIncidentPath bool `json:"onIncidentPath"`
	// Idle 两端都是服务、AIOps 依赖图里这条调用最近没调用（超过 IdleAfterSeconds 没见到，不再沿它传风险）
	Idle bool `json:"idle"`
}

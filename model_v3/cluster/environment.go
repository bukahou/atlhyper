package cluster

import "time"

// EnvironmentEvery Station 多久认一次环境：装了新的入口、换了版本，一两分钟内看得到
const EnvironmentEvery = time.Minute

// EnvironmentStoreEvery 要查库的那几样（日志从哪来、占了多少盘）多久看一次；EnvironmentLogWindow 看最近多久的日志
const (
	EnvironmentStoreEvery = 5 * time.Minute
	EnvironmentLogWindow  = 15 * time.Minute
)

// Environment Station 看到的这个集群是什么样：只带 K8s 的标准字段与库里数出来的个数，是哪一种由主控认。
// 旧版 Station 不带（nil）
type Environment struct {
	CheckedAt time.Time `json:"checkedAt"`
	// Version API server 报的版本（/version 的 gitVersion）；没问到为空串
	Version string `json:"version,omitempty"`
	// IngressClasses / GatewayClasses 装着哪几种入口：名字与它写着的控制器
	IngressClasses []EnvironmentClass `json:"ingressClasses,omitempty"`
	GatewayClasses []EnvironmentClass `json:"gatewayClasses,omitempty"`
	// APIGroups API server 上有哪几组接口（网格、网络插件、metrics-server 装了会多出各自的一组）
	APIGroups []string `json:"apiGroups,omitempty"`
	// NodeAnnotations 节点上的注解的键，去掉斜杠后面的（flannel.alpha.coreos.com 这样）：Flannel、Calico 把自己的数记在上面
	NodeAnnotations []string `json:"nodeAnnotations,omitempty"`
	// Unread 这几样没有读到（没有权限、出错）：不能当成没有
	Unread []string `json:"unread,omitempty"`
	// ContainerLogs 收容器日志的情况；nil = 不知道（清单里没有告诉 Station，或没有装遥测）
	ContainerLogs *ContainerLogSources `json:"containerLogs,omitempty"`
	// Scrapes 采集器主动去抓哪几样；nil = 不知道（清单里没有告诉 Station）
	Scrapes *CollectorScrapes `json:"scrapes,omitempty"`
	// IngressScrapes 采集器从各种入口抓得怎么样，只列找到了的；nil = 没有查到（旧版 Station 不带），空 = 一种都没有找到
	IngressScrapes []IngressScrape `json:"ingressScrapes"`
	// Store 存监控数据的库占了多少；nil = 没有查到
	Store *StoreUsage `json:"store,omitempty"`
}

// Environment.Unread 里的几项
const (
	EnvironmentVersion        = "version"
	EnvironmentIngressClasses = "ingressClasses"
	EnvironmentGatewayClasses = "gatewayClasses"
	EnvironmentAPIGroups      = "apiGroups"
	EnvironmentNodes          = "nodes"
)

// EnvironmentClass 一种入口
type EnvironmentClass struct {
	Name       string `json:"name"`
	Controller string `json:"controller"`
	// Default 没写用哪一种的 Ingress 归它（ingressclass.kubernetes.io/is-default-class）
	Default bool `json:"default,omitempty"`
}

// CollectorScrapes Station 的采集器主动去抓什么：开着而没有收到，与没有开，是两回事
type CollectorScrapes struct {
	Ingress     bool `json:"ingress"`     // 入口的请求，认得出的几种都抓；只认得 Cilium 的旧版 Station 不带
	CiliumEnvoy bool `json:"ciliumEnvoy"` // 其中 Cilium 的那一种
	CiliumDrops bool `json:"ciliumDrops"` // 丢包
}

// 采集器认得出的几种入口
const (
	IngressNginx   = "ingress-nginx"
	IngressTraefik = "traefik"
	IngressCilium  = "cilium-envoy"
)

// EnvironmentIngressWindow 看最近多久从入口抓到了什么
const EnvironmentIngressWindow = 10 * time.Minute

// IngressScrape 采集器从一种入口抓得怎么样（最近 EnvironmentIngressWindow）
type IngressScrape struct {
	Kind string `json:"kind"`
	// Reached / Failed 找到了几个实例：抓得到的、抓不到的（连不上、超时）
	Reached int `json:"reached"`
	Failed  int `json:"failed"`
	// Backends 有几个后端的请求数；没有请求的也算（数还在，没有增加）
	Backends int `json:"backends"`
}

// ContainerLogSources 收哪些命名空间的容器日志，最近实际从哪几个工作负载收到
type ContainerLogSources struct {
	// Namespaces 设了要收的；空 = 一个都没设
	Namespaces []string `json:"namespaces"`
	// Received 最近 EnvironmentLogWindow 里收到容器日志的工作负载；nil = 还没有查到
	Received []LogSource `json:"received"`
}

// LogSource 一个工作负载最近的日志：Container 从容器的输出收来几条，App 应用自己用 OpenTelemetry 发来几条
type LogSource struct {
	Namespace string `json:"namespace"`
	Workload  string `json:"workload"` // 「种类/名字」；认不出工作负载时是 Pod 名
	Container int64  `json:"container"`
	App       int64  `json:"app,omitempty"`
}

const (
	// doubledAtLeast 容器那边至少这么多条才看；doubledShare 又至少是应用自己发的这么多成：只在启动时往标准输出打几行的不算
	doubledAtLeast = 20
	doubledShare   = 0.5
)

// Doubled 同样的日志收了两遍：应用用 OpenTelemetry 发，又被从容器的输出里收
func (s LogSource) Doubled() bool {
	return s.App > 0 && s.Container >= doubledAtLeast && float64(s.Container) >= doubledShare*float64(s.App)
}

// StoreUsage 存监控数据的库：已经占了多少、盘上还剩多少、最近一整天写进多少（字节）；没有的为 0
type StoreUsage struct {
	UsedBytes  int64 `json:"usedBytes"`
	FreeBytes  int64 `json:"freeBytes"`
	TotalBytes int64 `json:"totalBytes"`
	DayBytes   int64 `json:"dayBytes,omitempty"`
}

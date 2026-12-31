// atlhyper_agent_v2/config/types.go
// 配置结构体定义：环境变量名与默认值写在字段标签上（caarlos0/env），这里是唯一出处。
package config

import (
	"fmt"
	"net"
	"net/url"
	"strings"
	"time"

	"AtlHyper/model_v3/cluster"
)

// SchedulerConfig 调度器配置
type SchedulerConfig struct {
	SnapshotInterval    time.Duration `env:"AGENT_SNAPSHOT_INTERVAL" envDefault:"10s"`       // 快照采集间隔
	CommandPollInterval time.Duration `env:"AGENT_COMMAND_POLL_INTERVAL" envDefault:"100ms"` // 指令轮询间隔
	HeartbeatInterval   time.Duration `env:"AGENT_HEARTBEAT_INTERVAL" envDefault:"15s"`      // 心跳间隔
	OTelCacheTTL        time.Duration `env:"AGENT_OTEL_CACHE_TTL" envDefault:"10s"`          // OTel 概览缓存 TTL（与快照间隔一致）
	OTelDashboardTTL    time.Duration `env:"AGENT_OTEL_DASHBOARD_TTL" envDefault:"30s"`      // OTel Dashboard 列表缓存 TTL（dev 可放宽以减轻共用 ClickHouse 压力）
}

// TimeoutConfig 超时配置
type TimeoutConfig struct {
	HTTPClient      time.Duration `env:"AGENT_TIMEOUT_HTTP_CLIENT" envDefault:"90s"`      // HTTP 客户端超时（含长轮询，需大于 Master 长轮询超时）
	SnapshotCollect time.Duration `env:"AGENT_TIMEOUT_SNAPSHOT_COLLECT" envDefault:"30s"` // 快照采集操作超时
	CommandPoll     time.Duration `env:"AGENT_TIMEOUT_COMMAND_POLL" envDefault:"60s"`     // 指令轮询操作超时（长轮询）
	CommandExec     time.Duration `env:"AGENT_TIMEOUT_COMMAND_EXEC" envDefault:"60s"`     // 单条指令执行超时（独立于长轮询）
	CommandReport   time.Duration `env:"AGENT_TIMEOUT_COMMAND_REPORT" envDefault:"10s"`   // 指令结果回报超时
	Heartbeat       time.Duration `env:"AGENT_TIMEOUT_HEARTBEAT" envDefault:"10s"`        // 心跳操作超时
}

// MasterConfig Master 通信配置
type MasterConfig struct {
	URL   string `env:"AGENT_MASTER_URL" envDefault:"http://localhost:8081"` // Master AgentSDK 端口（非 Gateway 端口）
	Token string `env:"AGENT_MASTER_TOKEN,required,notEmpty"`                // 集群令牌（Master 签发，必填）。⛔ 凭证，无默认值，不得写入日志
}

// KubernetesConfig Kubernetes 连接配置
type KubernetesConfig struct {
	KubeConfig string `env:"AGENT_KUBECONFIG"` // kubeconfig 文件路径；空则取 KUBECONFIG，再空则使用 InCluster 模式
}

// AgentConfig Agent 基础配置
type AgentConfig struct {
	ClusterID  string `env:"AGENT_CLUSTER_ID"`                     // 集群唯一标识；空则自动获取集群 UID
	HealthAddr string `env:"AGENT_HEALTH_ADDR" envDefault:":8082"` // 健康检查服务的监听地址（探针用）
	// PodNamespace / PodName 所在的命名空间与 Pod（Downward API，报 OpenTelemetry 资源属性用）；
	// 没配时命名空间读 Pod 里挂的服务账号文件，Pod 名取主机名
	PodNamespace string `env:"POD_NAMESPACE"`
	PodName      string `env:"POD_NAME"`
}

// LogConfig 日志配置
type LogConfig struct {
	Level  string `env:"AGENT_LOG_LEVEL" envDefault:"info"`  // 日志级别: debug / info / warn / error
	Format string `env:"AGENT_LOG_FORMAT" envDefault:"text"` // 日志格式: text / json
}

// ClickHouseConfig ClickHouse 连接配置
type ClickHouseConfig struct {
	Endpoint string        `env:"AGENT_CLICKHOUSE_ENDPOINT"`                       // ClickHouse 地址，如 "clickhouse://localhost:9000"；为空则不连接（纯 K8s 模式）
	Database string        `env:"AGENT_CLICKHOUSE_DATABASE" envDefault:"atlhyper"` // 数据库名
	Timeout  time.Duration `env:"AGENT_CLICKHOUSE_TIMEOUT" envDefault:"10s"`       // 连接 / 查询超时
	// QueryMemoryMiB 一条查询在 ClickHouse 上最多用多少内存，由安装包按 ClickHouse 自己的上限算；最多 4096
	QueryMemoryMiB int `env:"AGENT_CLICKHOUSE_QUERY_MEMORY_MIB" envDefault:"4096"`
	// ContractCheckDelay 存储就绪后隔多久第一次核对库里的数据与查询对不对得上。采集节点的部件比本程序晚起来时要隔一会儿，
	// 不然会把「还没送到」报成「没有采」
	ContractCheckDelay time.Duration `env:"AGENT_CONTRACT_CHECK_DELAY" envDefault:"0s"`
	// ContainerLogNamespaces 各台节点上的 Agent 收哪些命名空间的容器日志（逗号隔开），由安装包告诉本程序：环境体检据此分清是没有设、还是设了没收到。
	// NoLogNamespaces = 一个都没设（空的变量按没有给处理，说不出「没设」）；没有给 = 不知道，见 LogNamespaces
	ContainerLogNamespaces string `env:"AGENT_CONTAINER_LOG_NAMESPACES"`
	// ScrapeIngress / ScrapeCiliumEnvoy / ScrapeCiliumDrops 采集器抓不抓入口的请求（与其中 Cilium 的那一种）、丢包：
	// 与同一个 Pod 里生成采集器配置的那一步读同名的变量。变量没有 = 不知道，见 Scrapes
	ScrapeIngress     *bool `env:"STATION_SCRAPE_INGRESS"`
	ScrapeCiliumEnvoy *bool `env:"STATION_SCRAPE_CILIUM_ENVOY"`
	ScrapeCiliumDrops *bool `env:"STATION_SCRAPE_CILIUM_DROPS"`
	// ScrapeMiddleware 采集器收不收中间件自己的状态。没有写就是收，与生成采集器配置的那一步一样
	ScrapeMiddleware bool `env:"STATION_SCRAPE_MIDDLEWARE" envDefault:"true"`
	// MiddlewareAccountsDir 用户给的只读账号挂在哪，与生成采集器配置的那一步同一处；没有写是清单里没有挂
	MiddlewareAccountsDir string `env:"STATION_MIDDLEWARE_ACCOUNTS_DIR"`
	// CollectorReloadsAccounts 同一个 Pod 里的采集器自己会重读那些账号，由安装包告诉本程序；没有写的是以前的清单，账号换了要重启
	CollectorReloadsAccounts bool `env:"STATION_COLLECTOR_RELOADS_ACCOUNTS" envDefault:"false"`
	// NodeAgents 各台节点上装了往这里送节点指标的 Agent，由安装包告诉本程序：一直没收到时才说得出是送不到，而不是没有装
	NodeAgents bool `env:"AGENT_NODE_AGENTS_INSTALLED" envDefault:"false"`
	// Hold 新到的数据在 ClickHouse 的内存里留多久再写到盘上，0 = 不留。没有给时见 HoldInMemory
	Hold *time.Duration `env:"AGENT_CLICKHOUSE_HOLD"`
}

// 在内存里留多久
const (
	defaultHold  = time.Minute
	shortestHold = 10 * time.Second
	longestHold  = 5 * time.Minute // 异常断电时最多丢这么久的
)

// HoldInMemory 新到的数据在 ClickHouse 的内存里留多久，0 = 不留。没有给时只对自带的（在同一个 Pod 里、经本机地址连）留：
// 别人的 ClickHouse 里不改表，那里也可能是多副本的
func (c ClickHouseConfig) HoldInMemory() time.Duration {
	if c.Hold != nil {
		return *c.Hold
	}
	if address, err := url.Parse(c.Endpoint); err != nil || !isLoopback(address.Hostname()) {
		return 0
	}
	return defaultHold
}

func isLoopback(host string) bool {
	return host == "localhost" || net.ParseIP(host).IsLoopback()
}

func (c ClickHouseConfig) checkHold() error {
	if c.Hold == nil || *c.Hold == 0 || *c.Hold >= shortestHold && *c.Hold <= longestHold {
		return nil
	}
	return fmt.Errorf("AGENT_CLICKHOUSE_HOLD 是 %s：要么 0（不留），要么 %s 到 %s", *c.Hold, shortestHold, longestHold)
}

// NoLogNamespaces 一个命名空间都没设时安装包写的值：不会是命名空间的名字
const NoLogNamespaces = "-"

// LogNamespaces 设了要收容器日志的命名空间：一个都没设为空切片，不知道为 nil
func (c ClickHouseConfig) LogNamespaces() []string {
	if strings.TrimSpace(c.ContainerLogNamespaces) == "" {
		return nil
	}
	out := []string{}
	if c.ContainerLogNamespaces == NoLogNamespaces {
		return out
	}
	for _, ns := range strings.Split(c.ContainerLogNamespaces, ",") {
		if ns = strings.TrimSpace(ns); ns != "" {
			out = append(out, ns)
		}
	}
	return out
}

// Scrapes 采集器主动去抓哪几样；Cilium 的两项有一项没有告诉本程序时为 nil。
// 入口那一项没有写时按抓算：生成采集器配置的那一步也是这个默认值
func (c ClickHouseConfig) Scrapes() *cluster.CollectorScrapes {
	if c.ScrapeCiliumEnvoy == nil || c.ScrapeCiliumDrops == nil {
		return nil
	}
	ingress := c.ScrapeIngress == nil || *c.ScrapeIngress
	return &cluster.CollectorScrapes{Ingress: ingress, CiliumEnvoy: ingress && *c.ScrapeCiliumEnvoy, CiliumDrops: *c.ScrapeCiliumDrops}
}

// NodeAgentsSince 从 now 起等各台节点上的 Agent；没有装时为零值
func (c ClickHouseConfig) NodeAgentsSince(now time.Time) time.Time {
	if !c.NodeAgents {
		return time.Time{}
	}
	return now
}

// ProbeConfig 外部探测：定时从外面打开路由资源里的域名
type ProbeConfig struct {
	Interval       time.Duration `env:"AGENT_PROBE_INTERVAL" envDefault:"30s"`        // 多久看一次哪些域名到时间了（每个域名自己的间隔由 Master 配置，最短 30 秒）
	Timeout        time.Duration `env:"AGENT_PROBE_TIMEOUT" envDefault:"10s"`         // 一次探测的上限
	ConfigInterval time.Duration `env:"AGENT_PROBE_CONFIG_INTERVAL" envDefault:"60s"` // 多久从 Master 拉一次配置、重读一次路由
	// OTLPEndpoint 结果发往的采集器（标准变量名，如 http://otel-collector.otel:4317）；空 = 探测照跑但结果不发
	OTLPEndpoint string `env:"OTEL_EXPORTER_OTLP_ENDPOINT"`
}

// AppConfig Agent 顶层配置结构体
type AppConfig struct {
	Log        LogConfig
	Agent      AgentConfig
	Master     MasterConfig
	Kubernetes KubernetesConfig
	Scheduler  SchedulerConfig
	Timeout    TimeoutConfig
	ClickHouse ClickHouseConfig
	Probe      ProbeConfig
}

// GlobalConfig 全局配置实例
var GlobalConfig AppConfig

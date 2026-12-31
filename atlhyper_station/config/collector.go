// Package config 读 Station 自己的环境变量。壳就是现有的 Agent，它的变量在 atlhyper_agent_v2/config，这里不重复
package config

import (
	"errors"
	"net/url"
	"os"
	"time"

	agentconfig "AtlHyper/atlhyper_agent_v2/config"
	"AtlHyper/atlhyper_station/collectorconfig"
	"AtlHyper/common/envkeys"

	"github.com/caarlos0/env/v11"
)

// collectorEnv 生成采集器配置要的环境变量。集群标识、ClickHouse 的地址与库名和壳用的是同一组变量：
// 采集器写进哪里、壳就从哪里读，写成两组会有一天对不上
type collectorEnv struct {
	Agent      agentconfig.AgentConfig
	ClickHouse agentconfig.ClickHouseConfig

	Retention      time.Duration `env:"STATION_DATA_RETENTION,required,notEmpty"`             // 链路、日志、指标留多久，如 168h
	MemoryLimitMiB int           `env:"STATION_COLLECTOR_MEMORY_LIMIT_MIB,required,notEmpty"` // 采集器自己限的内存，比容器的上限低
	MemorySpikeMiB int           `env:"STATION_COLLECTOR_MEMORY_SPIKE_MIB,required,notEmpty"` // 给突增留的余量
	QueueSize      int           `env:"STATION_COLLECTOR_QUEUE_SIZE,required,notEmpty"`       // 等着写进 ClickHouse 的最多排多少批（一批 512 条，指标 2048 个点），满了就挡住发送方
	QueueConsumers int           `env:"STATION_COLLECTOR_QUEUE_CONSUMERS,required,notEmpty"`  // 同时写的有几路

	// ClickHouse 要登录时写账号；密码由采集器从环境变量 CLICKHOUSE_PASSWORD 读（见 ClickHousePassword），写成文件的配置里没有
	ClickHouseUsername string `env:"STATION_CLICKHOUSE_USERNAME"`

	// 主动去抓的几样，false = 不抓。入口认得出的几种都抓，集群里没有的那几种不占资源；ScrapeCiliumEnvoy 只管其中 Cilium 的那一种
	ScrapeKubelet     bool `env:"STATION_SCRAPE_KUBELET" envDefault:"true"`
	ScrapeIngress     bool `env:"STATION_SCRAPE_INGRESS" envDefault:"true"`
	ScrapeCiliumEnvoy bool `env:"STATION_SCRAPE_CILIUM_ENVOY" envDefault:"true"`
	ScrapeCiliumDrops bool `env:"STATION_SCRAPE_CILIUM_DROPS" envDefault:"true"`
	// 与壳用的是同一个变量（atlhyper_agent_v2/config）：采集器不收时，壳要说是关着的
	ScrapeMiddleware bool `env:"STATION_SCRAPE_MIDDLEWARE" envDefault:"true"`
}

// LoadCollectorParams 从环境变量读出 Station 里那一个采集器的参数；缺了、写错的一次说全，都写着变量名
func LoadCollectorParams() (collectorconfig.StationParams, error) {
	cfg, err := env.ParseAs[collectorEnv]()
	problems := []error{envkeys.Named(err, collectorEnv{})}
	if cfg.Agent.ClusterID == "" {
		// Agent 没配时会去读集群的 UID；这一步不连集群，要写明
		problems = append(problems, errors.New("AGENT_CLUSTER_ID 没有配：它会写进每条数据的 cluster.name"))
	}
	address, err := nativeAddress(cfg.ClickHouse.Endpoint)
	problems = append(problems, err)
	if err := errors.Join(problems...); err != nil {
		return collectorconfig.StationParams{}, err
	}
	return collectorconfig.StationParams{
		ClusterName: cfg.Agent.ClusterID,
		ClickHouse: collectorconfig.ClickHouseParams{
			Address: address, Database: cfg.ClickHouse.Database, Retention: cfg.Retention, Username: cfg.ClickHouseUsername,
		},
		Scrape: collectorconfig.ScrapeParams{Kubelet: cfg.ScrapeKubelet, Ingress: cfg.ScrapeIngress, CiliumEnvoy: cfg.ScrapeCiliumEnvoy, CiliumDrops: cfg.ScrapeCiliumDrops, Middleware: cfg.ScrapeMiddleware},
		Memory: collectorconfig.MemoryParams{LimitMiB: cfg.MemoryLimitMiB, SpikeLimitMiB: cfg.MemorySpikeMiB},
		Queue:  collectorconfig.QueueParams{Size: cfg.QueueSize, Consumers: cfg.QueueConsumers},
	}, nil
}

// nativeAddress 从 clickhouse://主机:端口 里取出 主机:端口。
// ⛔ 报错不带原文：地址里可能有账号密码
func nativeAddress(endpoint string) (string, error) {
	if endpoint == "" {
		return "", errors.New("AGENT_CLICKHOUSE_ENDPOINT 没有配：要写成 clickhouse://主机:端口")
	}
	u, err := url.Parse(endpoint)
	if err != nil || (u.Scheme != "clickhouse" && u.Scheme != "tcp") || u.Host == "" {
		return "", errors.New("AGENT_CLICKHOUSE_ENDPOINT 不对：要写成 clickhouse://主机:端口（原生协议的端口，一般是 9000）")
	}
	if u.User != nil {
		return "", errors.New("AGENT_CLICKHOUSE_ENDPOINT 里带了账号密码：生成的配置会写在磁盘上，不接受。要登录的 ClickHouse 把账号写在 STATION_CLICKHOUSE_USERNAME，密码由采集器从 CLICKHOUSE_PASSWORD 读")
	}
	return u.Host, nil
}

// ClickHousePassword 要登录的 ClickHouse 的密码
func ClickHousePassword() string { return os.Getenv("CLICKHOUSE_PASSWORD") }

// MiddlewareAccountDirs 中间件的只读账号从哪读（用户的 Secret 挂在那里）、抄到哪给采集器（只有配置写成文件的那条路要抄）。
// 都可以没有：清单没有换过的，照旧只收不要账号的
func MiddlewareAccountDirs() (from, to string) {
	return os.Getenv("STATION_MIDDLEWARE_ACCOUNTS_DIR"), os.Getenv("STATION_COLLECTOR_SECRETS_DIR")
}

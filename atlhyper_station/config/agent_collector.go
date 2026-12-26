package config

import (
	"time"

	"AtlHyper/atlhyper_station/collectorconfig"
	"AtlHyper/common/envkeys"

	"github.com/caarlos0/env/v11"
)

// agentCollectorEnv 每台机器上那一个采集器要的环境变量。
// 和 collectorEnv 没有共用的：它不连 ClickHouse，集群名由 Station 写，这里都不要求
type agentCollectorEnv struct {
	// 由 K8s 填进来的（fieldRef）：在哪台机器上、自己是哪个 Pod
	NodeName     string `env:"NODE_NAME,required,notEmpty"`
	PodName      string `env:"POD_NAME,required,notEmpty"`
	PodNamespace string `env:"POD_NAMESPACE,required,notEmpty"`
	PodUID       string `env:"POD_UID,required,notEmpty"`

	NodeExporterAddress   string `env:"AGENT_NODE_EXPORTER_ADDRESS,required,notEmpty"` // 去哪抓，主机:端口
	NodeExporterContainer string `env:"AGENT_NODE_EXPORTER_CONTAINER"`                 // node-exporter 是这个 Pod 里的哪个容器；用机器上已有的那一个时不写

	StationURL string        `env:"AGENT_STATION_URL,required,notEmpty"` // Station 收数据的地址，如 http://otel-collector:4318
	Buffer     time.Duration `env:"AGENT_BUFFER,required,notEmpty"`      // Station 收不了的时候最多攒多久，如 15m；攒得越久内存用得越多

	MemoryLimitMiB int    `env:"AGENT_COLLECTOR_MEMORY_LIMIT_MIB,required,notEmpty"` // 采集器自己限的内存，比容器的上限低
	MemorySpikeMiB int    `env:"AGENT_COLLECTOR_MEMORY_SPIKE_MIB,required,notEmpty"` // 给突增留的余量
	HealthAddress  string `env:"AGENT_COLLECTOR_HEALTH_ADDRESS,required,notEmpty"`   // 健康检查听在哪，主机:端口
	MetricsAddress string `env:"AGENT_COLLECTOR_METRICS_ADDRESS,required,notEmpty"`  // 自身的指标听在哪，主机:端口
}

// LoadAgentCollectorParams 从环境变量读出每台机器上那一个采集器的参数；缺了、写错的一次说全，都写着变量名
func LoadAgentCollectorParams() (collectorconfig.AgentParams, error) {
	cfg, err := env.ParseAs[agentCollectorEnv]()
	if err != nil {
		return collectorconfig.AgentParams{}, envkeys.Named(err, agentCollectorEnv{})
	}
	return collectorconfig.AgentParams{
		NodeName:       cfg.NodeName,
		NodeExporter:   collectorconfig.NodeExporterParams{Address: cfg.NodeExporterAddress, Container: cfg.NodeExporterContainer},
		Pod:            collectorconfig.PodParams{Name: cfg.PodName, Namespace: cfg.PodNamespace, UID: cfg.PodUID},
		StationURL:     cfg.StationURL,
		Buffer:         cfg.Buffer,
		Memory:         collectorconfig.MemoryParams{LimitMiB: cfg.MemoryLimitMiB, SpikeLimitMiB: cfg.MemorySpikeMiB},
		HealthAddress:  cfg.HealthAddress,
		MetricsAddress: cfg.MetricsAddress,
	}, nil
}

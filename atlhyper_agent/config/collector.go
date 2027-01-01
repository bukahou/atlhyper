// Package config 读每台机器上那个 Agent 自己的环境变量
package config

import (
	"errors"
	"net"
	"strconv"
	"strings"
	"time"

	"AtlHyper/common/collectorconfig"
	"AtlHyper/common/envkeys"

	"github.com/caarlos0/env/v11"
)

// agentCollectorEnv 每台机器上那一个采集器要的环境变量。
// 和 Station 的没有共用的：它不连 ClickHouse，集群名由 Station 写，这里都不要求
type agentCollectorEnv struct {
	// 由 K8s 填进来的（fieldRef）：在哪台机器上、自己是哪个 Pod
	NodeName     string `env:"NODE_NAME,required,notEmpty"`
	PodName      string `env:"POD_NAME,required,notEmpty"`
	PodNamespace string `env:"POD_NAMESPACE,required,notEmpty"`
	PodUID       string `env:"POD_UID,required,notEmpty"`

	// 节点指标、kubelet 的用量、容器日志、应用送来的，至少有一样
	// 自己读这台机器：它的 /proc、/sys 与根目录挂在哪，三个一起给。改抓机器上已有的 node-exporter 时不写这三个，写它的地址；都不写 = 不采
	NodeProc              string `env:"AGENT_NODE_PROC"`
	NodeSys               string `env:"AGENT_NODE_SYS"`
	NodeRoot              string `env:"AGENT_NODE_ROOT"`
	NodeExporterAddress   string `env:"AGENT_NODE_EXPORTER_ADDRESS"`           // 去哪抓已有的 node-exporter，主机:端口
	NodeExporterContainer string `env:"AGENT_NODE_EXPORTER_CONTAINER"`         // 给出节点指标的是这个 Pod 里的哪个容器：自己读时是自己；用机器上已有的那一个时不写
	ProgramUsage          bool   `env:"AGENT_PROGRAM_USAGE" envDefault:"true"` // 自己读这台机器时，每个程序用了多少读不读
	DiskHealthFile        string `env:"AGENT_DISK_HEALTH_FILE"`                // 盘的健康由另一个小程序写在哪个文件；没有装它的不写
	// 本机 kubelet 的端口，一般是 10250；不写 = 不采 Pod、容器与存储卷的用量（由 Station 去抓的那种装法）。
	// 采的话要写 NODE_IP，还要给采集器一个能读 nodes/stats 与 nodes/metrics 的账号
	KubeletPort uint16 `env:"AGENT_KUBELET_PORT"`
	NodeIP      string `env:"NODE_IP"` // 这台机器自己的地址，由 K8s 填进来（status.hostIP）
	// 收哪些命名空间里容器的标准输出，逗号分隔；不写 = 不收。不能有自己所在的那一个
	LogNamespaces []string `env:"AGENT_LOG_NAMESPACES"`
	// 各个日志文件读到哪了记在哪个目录：换一个 Pod 之后还要在，所以要挂宿主机的目录；采集器要写得进去。不收日志时用不到
	LogPositionDir string `env:"AGENT_LOG_POSITION_DIR" envDefault:"/var/lib/atlhyper-agent"`

	// 本节点上的应用把数据送到哪两个端口（OTLP），听在 NODE_IP 上，只收这台机器上来的；两个一起给。不写 = 不收，应用直接送 Station
	AppsGRPCPort uint16 `env:"AGENT_APPS_GRPC_PORT"`
	AppsHTTPPort uint16 `env:"AGENT_APPS_HTTP_PORT"`

	StationURL string        `env:"AGENT_STATION_URL,required,notEmpty"` // Station 收数据的地址，如 http://station:4318；⛔ 不能写应用用的那个，它指着的可能就是 Agent 自己
	Buffer     time.Duration `env:"AGENT_BUFFER,required,notEmpty"`      // Station 收不了的时候节点指标与 kubelet 的用量最多攒多久，如 15m；攒得越久内存用得越多

	MemoryLimitMiB int    `env:"AGENT_COLLECTOR_MEMORY_LIMIT_MIB,required,notEmpty"` // 采集器自己限的内存，比容器的上限低
	MemorySpikeMiB int    `env:"AGENT_COLLECTOR_MEMORY_SPIKE_MIB,required,notEmpty"` // 给突增留的余量
	HealthAddress  string `env:"AGENT_COLLECTOR_HEALTH_ADDRESS,required,notEmpty"`   // 健康检查听在哪，主机:端口
	MetricsAddress string `env:"AGENT_COLLECTOR_METRICS_ADDRESS,required,notEmpty"`  // 自身的指标听在哪，主机:端口
}

// LoadAgentCollectorParams 从环境变量读出每台机器上那一个采集器的参数；缺了、写错的一次说全，都写着变量名
func LoadAgentCollectorParams() (collectorconfig.AgentParams, error) {
	cfg, err := env.ParseAs[agentCollectorEnv]()
	problems := []error{envkeys.Named(err, agentCollectorEnv{})}
	files := collectorconfig.NodeFiles{Proc: cfg.NodeProc, Sys: cfg.NodeSys, Root: cfg.NodeRoot}
	if files == (collectorconfig.NodeFiles{}) && cfg.NodeExporterAddress == "" && cfg.KubeletPort == 0 && len(cfg.LogNamespaces) == 0 && cfg.AppsGRPCPort == 0 && cfg.AppsHTTPPort == 0 {
		problems = append(problems, errors.New("AGENT_NODE_PROC、AGENT_NODE_SYS、AGENT_NODE_ROOT（这台机器的 /proc、/sys 与根目录挂在哪）、"+
			"AGENT_NODE_EXPORTER_ADDRESS（去哪抓 node-exporter，主机:端口）、AGENT_KUBELET_PORT（本机 kubelet 的端口）、"+
			"AGENT_LOG_NAMESPACES（收哪些命名空间的容器日志，逗号分隔）与 AGENT_APPS_GRPC_PORT、AGENT_APPS_HTTP_PORT（收应用数据的端口）都没有配：至少要有一样"))
	}
	if cfg.KubeletPort != 0 && cfg.NodeIP == "" {
		problems = append(problems, errors.New("写了 AGENT_KUBELET_PORT，没有写 NODE_IP：要给这台机器自己的地址（status.hostIP）"))
	}
	if (cfg.AppsGRPCPort == 0) != (cfg.AppsHTTPPort == 0) {
		problems = append(problems, errors.New("AGENT_APPS_GRPC_PORT 与 AGENT_APPS_HTTP_PORT 只写了一个：要一起给"))
	}
	if cfg.AppsGRPCPort != 0 && cfg.NodeIP == "" {
		problems = append(problems, errors.New("写了 AGENT_APPS_GRPC_PORT，没有写 NODE_IP：要给这台机器自己的地址（status.hostIP）"))
	}
	if err := errors.Join(problems...); err != nil {
		return collectorconfig.AgentParams{}, err
	}
	for i, namespace := range cfg.LogNamespaces { // 逗号后面习惯空一格
		cfg.LogNamespaces[i] = strings.TrimSpace(namespace)
	}
	onNode := func(port uint16) string {
		if port == 0 {
			return ""
		}
		return net.JoinHostPort(cfg.NodeIP, strconv.Itoa(int(port)))
	}
	return collectorconfig.AgentParams{
		NodeName:       cfg.NodeName,
		NodeExporter:   collectorconfig.NodeExporterParams{Files: files, Address: cfg.NodeExporterAddress, Container: cfg.NodeExporterContainer, SkipPrograms: !cfg.ProgramUsage, Disks: cfg.DiskHealthFile},
		Kubelet:        collectorconfig.KubeletParams{Address: onNode(cfg.KubeletPort)},
		Logs:           collectorconfig.LogParams{Namespaces: cfg.LogNamespaces, PositionDir: cfg.LogPositionDir},
		Apps:           collectorconfig.AppParams{GRPC: onNode(cfg.AppsGRPCPort), HTTP: onNode(cfg.AppsHTTPPort)},
		Pod:            collectorconfig.PodParams{Name: cfg.PodName, Namespace: cfg.PodNamespace, UID: cfg.PodUID},
		StationURL:     cfg.StationURL,
		Buffer:         cfg.Buffer,
		Memory:         collectorconfig.MemoryParams{LimitMiB: cfg.MemoryLimitMiB, SpikeLimitMiB: cfg.MemorySpikeMiB},
		HealthAddress:  cfg.HealthAddress,
		MetricsAddress: cfg.MetricsAddress,
	}, nil
}

// Package agent 每台机器上的那一个程序（cmd/atlhyper_agent）：读这台机器的 CPU、内存、磁盘、网卡、温度，抓本机的 kubelet，
// 读容器的标准输出，推给 Station。里面是官方采集器的库（embedded），做哪些事由 atlhyper_station/collectorconfig 按环境变量生成的配置定。
// 不在 K8s 里的机器上是同一个程序的另一种跑法，见 outside。
//
// 和 atlhyper_agent_v2 不是一回事：那是 Station 的壳，查 ClickHouse、把结果送给 Master。
package agent

import (
	"context"
	"path/filepath"

	"AtlHyper/atlhyper_agent/embedded"
	"AtlHyper/atlhyper_agent/sight"
	"AtlHyper/atlhyper_station/collectorconfig"
	"AtlHyper/atlhyper_station/config"
	"AtlHyper/common/buildinfo"
	"AtlHyper/common/embeddedcollector"
	"AtlHyper/common/logger"
)

var log = logger.Module("Agent")

// RunFromEnv 按环境变量跑起来，收到停止信号（SIGTERM、SIGINT）后把手里攒着的送完再退出。
// 环境变量见 atlhyper_station/config 的 agent_collector.go
func RunFromEnv(ctx context.Context) error {
	params, err := config.LoadAgentCollectorParams()
	if err != nil {
		return err
	}
	content, err := collectorconfig.Render(params)
	if err != nil {
		return err
	}
	sight.Narrow(sight.OfNode(seenBy(params)))
	collector, err := embedded.Program.NewCollector(content, embeddedcollector.StopOnSignals)
	if err != nil {
		return err
	}
	log.Info("Agent 启动", "version", buildinfo.Version(), "collector", embeddedcollector.LibraryVersion(), "node", params.NodeName)
	return collector.Run(ctx)
}

// Narrow 只关好，不跑：照环境变量里写的，与跑起来时看得到的一样
func Narrow() error {
	params, err := config.LoadAgentCollectorParams()
	if err == nil {
		sight.Narrow(sight.OfNode(seenBy(params)))
	}
	return err
}

// seenBy 收这些要看哪里
func seenBy(p collectorconfig.AgentParams) sight.Node {
	seen := sight.Node{Proc: p.NodeExporter.Files.Proc, Sys: p.NodeExporter.Files.Sys}
	if p.NodeExporter.Disks != "" {
		seen.Disks = filepath.Dir(p.NodeExporter.Disks)
	}
	if p.Kubelet.Address != "" {
		seen.Token = filepath.Dir(collectorconfig.ServiceAccountToken)
	}
	if len(p.Logs.Namespaces) > 0 {
		seen.Logs, seen.Positions = collectorconfig.ContainerLogsDir, p.Logs.PositionDir
	}
	return seen
}

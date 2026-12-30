// Package agent 每台机器上的那一个程序（cmd/atlhyper_agent）：读这台机器的 CPU、内存、磁盘、网卡、温度，抓本机的 kubelet，
// 读容器的标准输出，推给 Station。里面是官方采集器的库（embedded），做哪些事由 atlhyper_station/collectorconfig 按环境变量生成的配置定。
// 不在 K8s 里的机器上是同一个程序的另一种跑法，见 outside。
//
// 和 atlhyper_agent_v2 不是一回事：那是 Station 的壳，查 ClickHouse、把结果送给 Master。
package agent

import (
	"context"

	"AtlHyper/atlhyper_agent/embedded"

	"AtlHyper/atlhyper_station/collectorconfig"
	"AtlHyper/atlhyper_station/config"
	"AtlHyper/common/buildinfo"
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
	collector, err := embedded.NewCollector(content, embedded.StopOnSignals)
	if err != nil {
		return err
	}
	log.Info("Agent 启动", "version", buildinfo.Version(), "collector", embedded.LibraryVersion(), "node", params.NodeName)
	return collector.Run(ctx)
}

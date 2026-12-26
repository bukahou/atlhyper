// AtlHyper Agent V2 入口程序
//
// Agent V2 是多集群 K8s 监控系统的数据采集组件，部署在每个被监控的 K8s 集群中。
//
// 主要功能:
//   - 定时采集集群资源快照 (Pod, Node, Deployment 等)，推送给 Master
//   - 长轮询获取 Master 下发的指令 (扩缩容、重启、删除等)，执行后上报结果
//   - 心跳保活
//
// 架构:
//
//	┌─────────────┐
//	│   Master    │  ← 接收快照，下发指令
//	└──────┬──────┘
//	       │ HTTP (Gzip)
//	┌──────┴──────┐
//	│  Agent V2   │  ← 本程序
//	└──────┬──────┘
//	       │ client-go
//	┌──────┴──────┐
//	│  K8s API    │
//	└─────────────┘
//
// 常用的环境变量 (全部与默认值见 atlhyper_agent_v2/config/types.go):
//   - AGENT_MASTER_TOKEN: 集群令牌 (Master 签发)，必填
//   - AGENT_MASTER_URL: Master 的 Agent 入口地址 (不是网页接口的端口)
//   - AGENT_CLUSTER_ID: 集群标识，空则取集群 UID
//   - AGENT_KUBECONFIG: kubeconfig 路径，空则使用 InCluster 模式
//   - AGENT_SNAPSHOT_INTERVAL: 快照间隔，默认 10s
//   - AGENT_HEARTBEAT_INTERVAL: 心跳间隔，默认 15s
//   - AGENT_LOG_LEVEL: 日志级别 (debug/info/warn/error)，默认 info
//   - AGENT_LOG_FORMAT: 日志格式 (text/json)，默认 text
//
// 启动示例:
//
//	AGENT_CLUSTER_ID=prod-cluster AGENT_MASTER_URL=http://master:8081 AGENT_MASTER_TOKEN=<集群令牌> ./atlhyper_agent_v2
package main

import (
	"context"
	"os"

	agent "AtlHyper/atlhyper_agent_v2"
	"AtlHyper/common/logger"
)

func main() {
	if err := agent.RunFromEnv(context.Background()); err != nil {
		logger.Module("Agent").Error("Agent 退出", "err", err)
		os.Exit(1)
	}
}

// Agent 入口（AgentSDK）：启动配置校验与装配
package atlhyper_master

import (
	"fmt"

	"AtlHyper/atlhyper_master/intake/agentsdk"
	"AtlHyper/atlhyper_master/resolve/actions"
	"AtlHyper/atlhyper_master/self/config"
)

// agentEntrySettings 校验过的 Agent 入口配置
type agentEntrySettings struct {
	authMode         agentsdk.AuthMode
	maxSnapshotBytes int64
}

// resolveAgentEntrySettings 把配置里的字符串与数字换成 AgentSDK 用的取值。
//
// 认证模式写错时启动失败，而不是悄悄落到某一档：
// 运维以为开了强制、实际只在告警（或反过来把所有 Agent 拒之门外），都比启动不了更难发现。
func resolveAgentEntrySettings(cfg config.AgentSDKConfig) (agentEntrySettings, error) {
	mode, err := agentsdk.ParseAuthMode(cfg.AuthMode)
	if err != nil {
		return agentEntrySettings{}, fmt.Errorf("MASTER_AGENT_AUTH_MODE: %w", err)
	}
	if cfg.MaxSnapshotMB <= 0 {
		return agentEntrySettings{}, fmt.Errorf("MASTER_AGENTSDK_MAX_SNAPSHOT_MB 必须是正整数，实际 %d", cfg.MaxSnapshotMB)
	}
	return agentEntrySettings{
		authMode:         mode,
		maxSnapshotBytes: int64(cfg.MaxSnapshotMB) << 20,
	}, nil
}

// newAgentServer Station 连进来的入口：收快照、取指令、收回执，认各集群的令牌与机器
func newAgentServer(cfg *config.AppConfig, startup startupParts, modules moduleParts) *agentsdk.Server {
	// 初始化 AgentSDK
	agentServer := agentsdk.NewServer(agentsdk.Config{
		Port:           cfg.Server.AgentSDKPort,
		CommandTimeout: cfg.Timeout.CommandPoll,
		Bus:            modules.bus,
		Parallel:       agentsdk.ParallelReads{Ops: cfg.AgentReads.PageQueries, AI: cfg.AgentReads.AIQueries},
		Processor:      modules.processor,
		CmdRepo:        modules.db.Command,
		Gate:           modules.planner,         // 方案的指令交给 Agent 之前再核对一次：事件恢复了、自动执行关了的撤掉
		NoteReceipt:    actions.NoteLateReceipt, // 方案已有结论之后才到的回执补记进方案与事件时间线

		AuthMode:         startup.agentEntry.authMode,
		Clusters:         modules.db.Cluster,
		AuthStatus:       startup.agentAuth,
		MaxSnapshotBytes: startup.agentEntry.maxSnapshotBytes,
		ProbeTargets:     modules.probes,
		ProtocolStatus:   startup.agentProtocol,
		Machines:         modules.machines,
	})
	log.Info("AgentSDK 初始化完成",
		"port", cfg.Server.AgentSDKPort,
		"authMode", startup.agentEntry.authMode,
		"maxSnapshotMB", cfg.AgentSDK.MaxSnapshotMB)

	return agentServer
}

// station_reads_wiring.go 装配主控：发给 Station 的指令，与经它现查的几样。

package atlhyper_master

import (
	"AtlHyper/atlhyper_master/api/operations"
	"AtlHyper/atlhyper_master/detect/probes"
	"AtlHyper/atlhyper_master/intake/agentquery"
	"AtlHyper/atlhyper_master/intake/hourstats"
	"AtlHyper/atlhyper_master/intake/podmetrics"
	"AtlHyper/atlhyper_master/services/entrypath"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/wiring"
)

// stationReadParts 给 Station 发指令的服务，与经它现查的几样（探测结果、服务统计、Pod 的资源曲线）
type stationReadParts struct {
	commands   *operations.CommandService
	adminOps   *operations.AdminService
	probes     *probes.Service
	entryPaths *entrypath.Service
	hourStats  *hourstats.Service
	queries    *agentquery.Runner
	podMetrics *podmetrics.Service
}

// newStationReads 探测结果、入口路径、按整点存下的统计造好就接到引擎上；探测也经 queries 查，所以 queries 造好再接回给它
func newStationReads(data storageParts, engine aiops.Engine) stationReadParts {
	// 初始化 Operations（写入路径，AI Service 依赖 cmdOps）
	cmdOps := operations.NewCommandService(data.bus, data.db.Command, wiring.StorePresence{Store: data.store})
	adminOps := operations.NewAdminService(data.db.AIKey, data.db.AIProvider, data.db.AIRoleBudget)
	log.Info("操作服务初始化完成")

	// 外部探测：配置存这里（Agent 拉），结果经指令通道查 Agent
	probeSvc := probes.NewProbeService(data.db.ProbeTarget, data.db.ProbeOpened, data.db.SLO, cmdOps, data.store).WithReach(data.db.ProbeAnswered, data.db.ProbeOutside)
	engine.SetProbeFailures(probeSvc) // 被连带对象的域名一层：读自带检测已经读到的探测结果，不另查
	// 入口路径：声明的共用组件存库，网关那一段每次从快照推（集群设置、故障链的变更关联、调查的上下文共用）
	entryPaths := wiring.NewEntryPaths(data.db, data.store, engine)

	// Pod 的资源曲线（C2）：经 Agent 取 kubelet 统计；服务详情、故障链的 Pod 一环、回答里的 Pod 卡片共用
	// 长时间范围的链路统计与日志条数由按整点存下的小时合出来，存着的不够用时照旧整段现查
	hourStats := wiring.NewHourStats(data.db, cmdOps, data.store, engine)
	agentQueries := agentquery.NewAgentQueryRunner(hourStats)
	probeSvc.ShareQueries(agentQueries)
	podMetrics := podmetrics.NewPodMetricsService(agentQueries, data.store)

	return stationReadParts{
		commands: cmdOps, adminOps: adminOps, probes: probeSvc, entryPaths: entryPaths,
		hourStats: hourStats, queries: agentQueries, podMetrics: podMetrics,
	}
}

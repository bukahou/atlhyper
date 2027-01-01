// Package atlhyper_station Agent V2 核心包
//
// 本包提供 Agent 的启动器，负责:
//   - 初始化所有依赖 (SDK, Gateway, Repository, Service, Scheduler)
//   - 依赖注入和组装
//   - 生命周期管理 (启动、运行、停止)
//
// 使用方式:
//
//	config.LoadConfig()
//	agent, err := atlhyper_station.New()
//	agent.Run(ctx)
package atlhyper_station

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_station/concentrator"
	"AtlHyper/atlhyper_station/config"
	"AtlHyper/atlhyper_station/gateway"
	"AtlHyper/atlhyper_station/repository"
	chrepo "AtlHyper/atlhyper_station/repository/ch"
	"AtlHyper/atlhyper_station/repository/ch/memorytables"
	checkquery "AtlHyper/atlhyper_station/repository/ch/query/check"
	historyquery "AtlHyper/atlhyper_station/repository/ch/query/history"
	ingressquery "AtlHyper/atlhyper_station/repository/ch/query/ingress"
	logquery "AtlHyper/atlhyper_station/repository/ch/query/log"
	machinequery "AtlHyper/atlhyper_station/repository/ch/query/machine"
	middlewarequery "AtlHyper/atlhyper_station/repository/ch/query/middleware"
	nodequery "AtlHyper/atlhyper_station/repository/ch/query/node"
	podquery "AtlHyper/atlhyper_station/repository/ch/query/pod"
	probequery "AtlHyper/atlhyper_station/repository/ch/query/probe"
	tracequery "AtlHyper/atlhyper_station/repository/ch/query/trace"
	k8srepo "AtlHyper/atlhyper_station/repository/k8s"
	"AtlHyper/atlhyper_station/scheduler"
	sdkpkg "AtlHyper/atlhyper_station/sdk"
	chpkg "AtlHyper/atlhyper_station/sdk/impl/clickhouse"
	k8spkg "AtlHyper/atlhyper_station/sdk/impl/k8s"
	commandsvc "AtlHyper/atlhyper_station/service/command"
	"AtlHyper/atlhyper_station/service/machineintake"
	probesvc "AtlHyper/atlhyper_station/service/probe"
	snapshotsvc "AtlHyper/atlhyper_station/service/snapshot"
	"AtlHyper/common/buildinfo"
	"AtlHyper/common/logger"
	"AtlHyper/common/selfresource"
	"AtlHyper/model/cluster"
	"AtlHyper/model/machine"
)

var log = logger.Module("Agent")

// Agent 是 Agent V2 的主结构体
// 封装调度器，提供启动/运行/停止接口
type Agent struct {
	scheduler     *scheduler.Scheduler
	chClient      sdkpkg.ClickHouseClient         // 可选，nil 时不启动
	memory        *memorytables.Keeper            // 与 chClient 同时有
	store         *checkquery.StoreGate           // 存储从启动起就绪过没有（有 ClickHouse 时才有）
	contractWith  checkquery.ContractObjects      // 契约自检拿来对照的 K8s 对象
	probeExport   bool                            // 外部探测的结果有没有发出（发出时契约自检核对它们进了 ClickHouse）
	contractDelay time.Duration                   // 存储就绪后隔多久第一次契约自检
	conformance   *snapshotsvc.ConformanceChecker // 接入体检的自查（有 ClickHouse 时才有）
	environment   *snapshotsvc.EnvironmentWatcher // 这个集群是什么样
}

// New 创建并初始化 Agent 实例
//
// 使用 config.GlobalConfig 中的配置初始化各层组件。
// 调用前必须先调用 config.LoadConfig()。
//
// 初始化顺序:
//  1. SDK 层 - 连接 K8s API Server
//  2. Gateway 层 - 创建 Master 通信客户端
//  3. Repository 层 - 创建各资源仓库
//  4. Service 层 - 创建业务服务
//  5. Scheduler 层 - 创建调度器
//
// 返回:
//   - *Agent: Agent 实例
//   - error: 初始化错误 (通常是 K8s 连接失败)
func New() (*Agent, error) {
	cfg := &config.GlobalConfig

	// 1. 初始化 SDK (连接 K8s)
	k8sClient, err := k8spkg.NewClient(cfg.Kubernetes.KubeConfig)
	if err != nil {
		return nil, err
	}
	log.Info("K8s 客户端初始化完成")

	// 如果未配置 ClusterID，自动获取集群 UID (kube-system namespace 的 UID)
	if cfg.Agent.ClusterID == "" {
		ns, err := k8sClient.GetNamespace(context.Background(), "kube-system")
		if err != nil {
			return nil, fmt.Errorf("failed to get cluster UID: %w", err)
		}
		cfg.Agent.ClusterID = string(ns.UID)
		log.Info("自动检测 ClusterID", "cluster", cfg.Agent.ClusterID)
	}

	// 2. 初始化 Gateway (Master 通信)
	masterGw := gateway.NewMasterGateway(cfg.Master.URL, cfg.Agent.ClusterID, cfg.Master.Token, cfg.Timeout.HTTPClient)

	// 3. 初始化 Repository (数据访问层)
	kinds := newKindRepositories(k8sClient)
	routeRepo := k8srepo.NewRouteRepository(k8sClient, kinds.Ingresses, kinds.Services)
	platformSvc, err := newPlatformChecks(k8sClient, cfg.Agent)
	if err != nil {
		return nil, err
	}

	// 3.1 初始化 ClickHouse 客户端（可选）
	var traceQueryRepo repository.TraceQueryRepository
	var logQueryRepo repository.LogQueryRepository
	var metricsQueryRepo repository.MetricsQueryRepository
	var capacityQueryRepo repository.CapacityQueryRepository
	commandOpts := []commandsvc.Option{commandsvc.WithOwnNamespace(selfresource.K8sNamespaceOr(cfg.Agent.PodNamespace))}
	var conformance *snapshotsvc.ConformanceChecker
	// Argo CD 应用的同步策略：没装 Argo 时为空，没有读权限时快照沿用上一次（方案按「读不到策略」处理）
	snapshotOpts := []snapshotsvc.SnapshotOption{
		snapshotsvc.WithArgoApps(k8srepo.NewArgoAppRepository(k8sClient)),
		// HPA：变更记录判扩缩容是谁调的；读失败时这一类记为没采到
		snapshotsvc.WithHPAs(k8srepo.NewHPARepository(k8sClient)),
		// 随快照告诉 Master 配没配遥测的存储与探测结果的 OTLP 出口（按有没有配，不按现在连不连得上）：没配的页面说没有，不说没取到
		snapshotsvc.WithTelemetry(cfg.ClickHouse.Endpoint != ""), snapshotsvc.WithProbeExport(cfg.Probe.OTLPEndpoint != ""),
		snapshotsvc.WithPlatformChecks(platformSvc), snapshotsvc.WithAgentNamespace(selfresource.K8sNamespaceOr(cfg.Agent.PodNamespace)),
	}
	var sloQueryRepo repository.SLOQueryRepository
	var dashboardRepo repository.OTelDashboardRepository
	var probeQueryRepo repository.ProbeQueryRepository
	var chClient sdkpkg.ClickHouseClient
	var memory *memorytables.Keeper
	var store *checkquery.StoreGate
	var machineIntake *machineintake.Forwarder // 不在 K8s 里的机器送来的
	if cfg.ClickHouse.Endpoint != "" {
		opened, err := chpkg.NewClient(cfg.ClickHouse.Endpoint, cfg.ClickHouse.Database, cfg.ClickHouse.Timeout, int64(cfg.ClickHouse.QueryMemoryMiB)<<20)
		if err != nil {
			log.Warn("ClickHouse 客户端初始化失败，OTel 不可用", "err", err)
		} else {
			chClient = opened
			memory = memorytables.NewKeeper(opened, cfg.ClickHouse.HoldInMemory())
			store = checkquery.NewStoreGate(chClient)
			traceQueryRepo = tracequery.NewTraceQueryRepository(chClient)
			logQueryRepo = logquery.NewLogQueryRepository(chClient)
			metricsQueryRepo = nodequery.NewMetricsQueryRepository(chClient, kinds.Nodes)
			capacityQueryRepo = podquery.NewCapacityQueryRepository(chClient, kinds.Nodes)
			snapshotOpts = append(snapshotOpts, snapshotsvc.WithVolumesNow(capacityQueryRepo), snapshotsvc.WithPacketDrops(podquery.NewPacketDropRepository(chClient)), snapshotsvc.WithSiteHistory(ingressquery.NewSiteHistoryRepository(chClient)), snapshotsvc.WithNodeHistory(metricsQueryRepo), snapshotsvc.WithNodeAgents(cfg.ClickHouse.NodeAgents), snapshotsvc.WithStore(store))
			machineIntake = machineintake.NewForwarder(machine.CollectorAddress, machine.CollectorAppsAddress)
			snapshotOpts = append(snapshotOpts, snapshotsvc.WithMachines(machineSources(chClient, metricsQueryRepo, machineIntake)))
			sloQueryRepo = ingressquery.NewSLOQueryRepository(chClient, routeRepo)
			runtimeRepo := tracequery.NewRuntimeQueryRepository(chClient)
			conformance = snapshotsvc.NewConformanceChecker(checkquery.NewConformanceRepository(chClient), nil)
			snapshotOpts = append(snapshotOpts, snapshotsvc.WithRuntimeNow(runtimeRepo),
				snapshotsvc.WithServiceWorkloads(tracequery.NewServiceWorkloadRepository(chClient)),
				snapshotsvc.WithConformance(conformance), snapshotsvc.WithTelemetryIntake(checkquery.NewCollectorIntakeRepository(chClient)))
			commandOpts = append(commandOpts,
				commandsvc.WithGenAIQuery(tracequery.NewGenAIQueryRepository(chClient)),
				commandsvc.WithRuntimeQuery(runtimeRepo), commandsvc.WithMiddlewareHistory(middlewarequery.NewMiddlewareHistoryRepository(chClient)), commandsvc.WithHourStatsQuery(historyquery.NewHourStatsRepository(chClient)),
				commandsvc.WithPodSeriesQuery(podquery.NewPodSeriesQueryRepository(chClient)),
				commandsvc.WithIngressSeriesQuery(sloQueryRepo),
				commandsvc.WithConformanceRecheck(conformance), commandsvc.WithMachineLogsQuery(machinequery.NewMachineLogRepository(chClient)))
			freshnessQueryRepo := checkquery.NewFreshnessQueryRepository(chClient)
			dashboardRepo = chrepo.NewDashboardRepository(metricsQueryRepo, traceQueryRepo, sloQueryRepo, logQueryRepo, freshnessQueryRepo)
			probes := probequery.NewProbeQueryRepository(chClient)
			probeQueryRepo = probes
			commandOpts = append(commandOpts, commandsvc.WithHistoryHours(historyquery.NewHistoryHoursRepository(chClient, kinds.Nodes, routeRepo), routeRepo, probes))
			log.Info("ClickHouse 客户端初始化完成", "endpoint", config.RedactedEndpoint(cfg.ClickHouse.Endpoint))
		}
	}

	environment := newEnvironmentWatcher(cfg, k8sClient, chClient)
	snapshotOpts = append(snapshotOpts, snapshotsvc.WithEnvironment(environment), snapshotsvc.WithMiddleware(watchMiddleware(chClient, cfg.ClickHouse.ScrapeMiddleware, middlewareAccounts(cfg))))

	// 3.2 初始化 Concentrator（预聚合时序）
	var conc concentrator.TimeSeriesAggregator
	if cfg.ClickHouse.Endpoint != "" {
		conc = concentrator.NewConcentrator()
		log.Info("Concentrator 初始化完成")
	}

	// 4. 初始化 Service (业务逻辑层)
	snapshotSvc := snapshotsvc.NewSnapshotService(snapshotsvc.Deps{
		ClusterID: cfg.Agent.ClusterID, Kinds: kinds, Routes: routeRepo,
		Dashboard: dashboardRepo, Concentrator: conc, ProbeCounter: probeQueryRepo,
	}, snapshotOpts...)

	commandSvc := commandsvc.NewCommandService(commandsvc.Deps{
		ClusterID: cfg.Agent.ClusterID, Pods: kinds.Pods, Generic: k8srepo.NewGenericRepository(k8sClient),
		Traces: traceQueryRepo, Logs: logQueryRepo, Metrics: metricsQueryRepo, Capacity: capacityQueryRepo, Probes: probeQueryRepo,
	}, commandOpts...)

	// 4.1 外部探测：结果以 OTLP 指标发给采集器；没配出口时照跑但不发（页面上没有数据）
	probeEmitter := probesvc.NewNopEmitter()
	if cfg.Probe.OTLPEndpoint != "" {
		id := selfresource.Resolve(selfresource.Inputs{K8sNamespace: selfresource.K8sNamespaceOr(cfg.Agent.PodNamespace),
			PodName: cfg.Agent.PodName, Version: buildinfo.Version()})
		probeEmitter, err = probesvc.NewOTLPEmitter(context.Background(), cfg.Probe.OTLPEndpoint, cfg.Agent.ClusterID, id)
		if err != nil {
			return nil, fmt.Errorf("外部探测的 OTLP 出口: %w", err)
		}
		log.Info("外部探测指标的资源属性", "serviceNamespace", id.ServiceNamespace, "environment", id.Environment, "version", id.Version, "instance", id.InstanceID)
		if missing := selfresource.Missing(id.Attributes()); len(missing) > 0 {
			log.Warn("外部探测指标的资源属性里缺这几项标准项（OTEL_RESOURCE_ATTRIBUTES 给了的以它为准；环境按命名空间「atlhyper-<环境>」推）", "missing", missing)
		}
		log.Info("外部探测已启用", "interval", cfg.Probe.Interval.String(), "otlp", config.RedactedEndpoint(cfg.Probe.OTLPEndpoint))
	} else {
		log.Warn("没配 OTEL_EXPORTER_OTLP_ENDPOINT：外部探测照跑，结果不发出，SLO 页「从外面看」没有数据")
	}
	probeSvc := probesvc.NewProbeService(probesvc.Deps{ClusterID: cfg.Agent.ClusterID, Hosts: routeRepo, Config: masterGw, Prober: probesvc.NewHTTPProber(cfg.Probe.Timeout), Emitter: probeEmitter, History: probeQueryRepo, AlreadyLogged: gateway.IsProtocolRejection})

	// 5. 初始化 Scheduler (调度层)
	schedCfg := scheduler.Config{
		SnapshotInterval:     cfg.Scheduler.SnapshotInterval,
		CommandPollInterval:  cfg.Scheduler.CommandPollInterval,
		HeartbeatInterval:    cfg.Scheduler.HeartbeatInterval,
		SnapshotTimeout:      cfg.Timeout.SnapshotCollect,
		SnapshotPushTimeout:  cfg.Timeout.HTTPClient,
		CommandPollTimeout:   cfg.Timeout.CommandPoll,
		CommandExecTimeout:   cfg.Timeout.CommandExec,
		CommandReportTimeout: cfg.Timeout.CommandReport,
		HeartbeatTimeout:     cfg.Timeout.Heartbeat,
		ProbeInterval:        cfg.Probe.Interval,
		ProbeConfigInterval:  cfg.Probe.ConfigInterval,

		PlatformCheckInterval: cluster.PlatformCheckInterval,
	}
	sched := scheduler.New(schedCfg, snapshotSvc, commandSvc, masterGw)
	sched.SetProbeService(probeSvc)
	sched.SetPlatformCheckService(platformSvc)
	if machineIntake != nil {
		sched.SetMachineIntake(masterGw, machineIntake)
	}
	return &Agent{
		scheduler:     sched,
		chClient:      chClient,
		memory:        memory,
		store:         store,
		contractWith:  checkquery.ContractObjects{Nodes: kinds.Nodes, Pods: kinds.Pods, Volumes: kinds.PersistentVolumes},
		probeExport:   cfg.Probe.OTLPEndpoint != "",
		contractDelay: cfg.ClickHouse.ContractCheckDelay,
		conformance:   conformance,
		environment:   environment,
	}, nil
}

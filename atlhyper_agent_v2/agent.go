// Package atlhyper_agent_v2 Agent V2 核心包
//
// 本包提供 Agent 的启动器，负责:
//   - 初始化所有依赖 (SDK, Gateway, Repository, Service, Scheduler)
//   - 依赖注入和组装
//   - 生命周期管理 (启动、运行、停止)
//
// 使用方式:
//
//	config.LoadConfig()
//	agent, err := atlhyper_agent_v2.New()
//	agent.Run(ctx)
package atlhyper_agent_v2

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"AtlHyper/atlhyper_agent_v2/concentrator"
	"AtlHyper/atlhyper_agent_v2/config"
	"AtlHyper/atlhyper_agent_v2/gateway"
	"AtlHyper/atlhyper_agent_v2/repository"
	chrepo "AtlHyper/atlhyper_agent_v2/repository/ch"
	chquery "AtlHyper/atlhyper_agent_v2/repository/ch/query"
	k8srepo "AtlHyper/atlhyper_agent_v2/repository/k8s"
	"AtlHyper/atlhyper_agent_v2/scheduler"
	sdkpkg "AtlHyper/atlhyper_agent_v2/sdk"
	chpkg "AtlHyper/atlhyper_agent_v2/sdk/impl/clickhouse"
	k8spkg "AtlHyper/atlhyper_agent_v2/sdk/impl/k8s"
	commandsvc "AtlHyper/atlhyper_agent_v2/service/command"
	probesvc "AtlHyper/atlhyper_agent_v2/service/probe"
	snapshotsvc "AtlHyper/atlhyper_agent_v2/service/snapshot"
	"AtlHyper/common/buildinfo"
	"AtlHyper/common/httpserve"
	"AtlHyper/common/logger"
	"AtlHyper/common/selfresource"
	"AtlHyper/model_v3/apm"
)

var log = logger.Module("Agent")

// Agent 是 Agent V2 的主结构体
// 封装调度器，提供启动/运行/停止接口
type Agent struct {
	scheduler   *scheduler.Scheduler
	chClient    sdkpkg.ClickHouseClient         // 可选，nil 时不启动
	nodeRepo    repository.NodeRepository       // 契约自检核对节点标识用
	probeExport bool                            // 外部探测的结果有没有发出（发出时契约自检核对它们进了 ClickHouse）
	conformance *snapshotsvc.ConformanceChecker // 接入体检的自查（有 ClickHouse 时才有）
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
	repos := initRepositories(k8sClient)

	// 3.1 初始化 ClickHouse 客户端（可选）
	var otelSummaryRepo repository.OTelSummaryRepository
	var traceQueryRepo repository.TraceQueryRepository
	var logQueryRepo repository.LogQueryRepository
	var metricsQueryRepo repository.MetricsQueryRepository
	var capacityQueryRepo repository.CapacityQueryRepository
	var commandOpts []commandsvc.Option // 可选的查询仓库
	var conformance *snapshotsvc.ConformanceChecker
	// Argo CD 应用的同步策略：没装 Argo 时为空，没有读权限时快照沿用上一次（方案按「读不到策略」处理）
	snapshotOpts := []snapshotsvc.SnapshotOption{
		snapshotsvc.WithArgoApps(k8srepo.NewArgoAppRepository(k8sClient)),
		// HPA：变更记录判扩缩容是谁调的；读失败时这一类记为没采到
		snapshotsvc.WithHPAs(k8srepo.NewHPARepository(k8sClient)),
		// 外部探测的结果要经 OTLP 出口发给采集器；没配时探测照跑、结果发不出去（随快照告诉 Master）
		snapshotsvc.WithProbeExport(cfg.Probe.OTLPEndpoint != ""),
	}
	var sloQueryRepo repository.SLOQueryRepository
	var dashboardRepo repository.OTelDashboardRepository
	var probeQueryRepo repository.ProbeQueryRepository
	var chClient sdkpkg.ClickHouseClient
	if cfg.ClickHouse.Endpoint != "" {
		chClient, err = chpkg.NewClient(cfg.ClickHouse.Endpoint, cfg.ClickHouse.Database, cfg.ClickHouse.Timeout)
		if err != nil {
			log.Warn("ClickHouse 客户端初始化失败，OTel 不可用", "err", err)
		} else {
			otelSummaryRepo = chrepo.NewOTelSummaryRepository(chClient)
			traceQueryRepo = chquery.NewTraceQueryRepository(chClient)
			logQueryRepo = chquery.NewLogQueryRepository(chClient)
			metricsQueryRepo = chquery.NewMetricsQueryRepository(chClient, repos.node)
			capacityQueryRepo = chquery.NewCapacityQueryRepository(chClient, repos.node)
			snapshotOpts = append(snapshotOpts, snapshotsvc.WithVolumesNow(capacityQueryRepo))
			sloQueryRepo = chquery.NewSLOQueryRepository(chClient)
			runtimeRepo := chquery.NewRuntimeQueryRepository(chClient)
			conformance = snapshotsvc.NewConformanceChecker(chquery.NewConformanceRepository(chClient), nil)
			snapshotOpts = append(snapshotOpts, snapshotsvc.WithRuntimeNow(runtimeRepo),
				snapshotsvc.WithServiceWorkloads(chquery.NewServiceWorkloadRepository(chClient)),
				snapshotsvc.WithConformance(conformance))
			commandOpts = append(commandOpts,
				commandsvc.WithGenAIQuery(chquery.NewGenAIQueryRepository(chClient)),
				commandsvc.WithRuntimeQuery(runtimeRepo),
				commandsvc.WithPodSeriesQuery(chquery.NewPodSeriesQueryRepository(chClient)),
				commandsvc.WithIngressSeriesQuery(sloQueryRepo),
				commandsvc.WithConformanceRecheck(conformance))
			freshnessQueryRepo := chquery.NewFreshnessQueryRepository(chClient)
			dashboardRepo = chrepo.NewDashboardRepository(metricsQueryRepo, traceQueryRepo, sloQueryRepo, logQueryRepo, freshnessQueryRepo)
			probeQueryRepo = chquery.NewProbeQueryRepository(chClient)
			log.Info("ClickHouse 客户端初始化完成", "endpoint", config.RedactedEndpoint(cfg.ClickHouse.Endpoint))
		}
	}

	// 3.2 初始化 Concentrator（预聚合时序）
	var conc concentrator.TimeSeriesAggregator
	if cfg.ClickHouse.Endpoint != "" {
		conc = concentrator.NewConcentrator()
		log.Info("Concentrator 初始化完成")
	}

	// 4. 初始化 Service (业务逻辑层)
	routeRepo := k8srepo.NewRouteRepository(k8sClient, repos.ingress)
	snapshotSvc := snapshotsvc.NewSnapshotService(
		cfg.Agent.ClusterID,
		repos.pod, repos.node, repos.deployment,
		repos.statefulSet, repos.daemonSet, repos.replicaSet,
		repos.service, repos.ingress, repos.configMap,
		repos.secret, repos.namespace, repos.event,
		repos.job, repos.cronJob, repos.pv, repos.pvc,
		repos.resourceQuota, repos.limitRange,
		repos.networkPolicy, repos.serviceAccount,
		routeRepo,
		otelSummaryRepo,
		dashboardRepo,
		conc,
		probeQueryRepo, // SLO 扣掉自己的外部探测
		snapshotOpts...,
	)

	commandSvc := commandsvc.NewCommandService(
		cfg.Agent.ClusterID,
		repos.pod, repos.generic,
		traceQueryRepo, logQueryRepo, metricsQueryRepo, capacityQueryRepo, probeQueryRepo,
		commandOpts...,
	)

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
	probeSvc := probesvc.NewProbeService(routeRepo, masterGw, probesvc.NewHTTPProber(cfg.Probe.Timeout), probeEmitter)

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
	}
	sched := scheduler.New(schedCfg, snapshotSvc, commandSvc, masterGw)
	sched.SetProbeService(probeSvc)

	return &Agent{
		scheduler:   sched,
		chClient:    chClient,
		nodeRepo:    repos.node,
		probeExport: cfg.Probe.OTLPEndpoint != "",
		conformance: conformance,
	}, nil
}

// Run 运行 Agent
//
// 启动调度器后阻塞等待退出信号 (SIGINT/SIGTERM)。
// 收到信号后优雅停止调度器。
//
// 参数:
//   - ctx: 上下文，可用于外部取消
//
// 返回:
//   - error: 调度器停止时的错误
func (a *Agent) Run(ctx context.Context) error {
	if err := a.scheduler.Start(ctx); err != nil {
		return err
	}

	// 契约自检: otel_traces / otel_logs 的枚举字符串、node-exporter 指标清单、节点的主机标识
	// 都由 Collector exporter 或上报方 SDK 决定，对不上时查询会静默返回空行。启动时查一次并
	// 每 10 分钟重跑 —— 被观测应用往往在 Agent 启动之后才开始上报，只查一次会错过。
	if a.chClient != nil {
		go chquery.RunEnumContractChecks(ctx, a.chClient, a.nodeRepo, 10*time.Minute)
		if a.probeExport {
			go chquery.RunProbeContractChecks(ctx, a.chClient, 10*time.Minute)
		}
	}
	// 接入体检：每 10 分钟自查一次各服务报了哪些属性名、指标名，结果随快照带给主控
	if a.conformance != nil {
		go a.conformance.Run(ctx, apm.ConformanceInterval)
	}

	// 健康检查服务：先确认端口监听成功，失败即启动失败（不留一个探针永远连不上的进程）
	healthAddr := config.GlobalConfig.Agent.HealthAddr
	healthSrv := &http.Server{Addr: healthAddr, Handler: a.healthHandler(), ReadHeaderTimeout: 5 * time.Second}
	if err := httpserve.Start(healthSrv, func(err error) { log.Error("健康检查服务器异常", "err", err) }); err != nil {
		a.scheduler.Stop()
		return fmt.Errorf("健康检查服务: %w", err)
	}

	log.Info("Agent 启动成功", "healthAddr", healthAddr)

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	log.Info("正在关闭...")

	// 先停调度器（等各循环退出，进行中的查询不再用 ClickHouse 连接），再关连接，最后关健康检查
	stopErr := a.scheduler.Stop()

	if a.chClient != nil {
		if err := a.chClient.Close(); err != nil {
			log.Error("关闭 ClickHouse 连接失败", "err", err)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := healthSrv.Shutdown(shutdownCtx); err != nil {
		log.Error("关闭健康检查服务器失败", "err", err)
	}
	return stopErr
}

// healthHandler 健康检查：
//   - /health（存活）：快照循环还在按时完成，卡住就返回 503 让 K8s 重启
//   - /ready：最近一次快照推送成功的时刻（只供查看；Master 不可达时重启 Agent 无济于事，探针不看它）
func (a *Agent) healthHandler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if !a.scheduler.Alive(time.Now()) {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"status":"stalled","reason":"快照循环超过上限没有完成"}`))
			return
		}
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	})
	mux.HandleFunc("/ready", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		last := a.scheduler.LastPushOK()
		if last.IsZero() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"status":"not-pushed-yet"}`))
			return
		}
		_, _ = fmt.Fprintf(w, `{"status":"ok","lastPushAt":%q}`, last.UTC().Format(time.RFC3339))
	})
	return mux
}

// =============================================================================
// 内部辅助
// =============================================================================

// repositories 聚合所有 Repository 实例
// 用于简化依赖传递
type repositories struct {
	pod            repository.PodRepository
	node           repository.NodeRepository
	deployment     repository.DeploymentRepository
	statefulSet    repository.StatefulSetRepository
	daemonSet      repository.DaemonSetRepository
	replicaSet     repository.ReplicaSetRepository
	service        repository.ServiceRepository
	ingress        repository.IngressRepository
	configMap      repository.ConfigMapRepository
	secret         repository.SecretRepository
	namespace      repository.NamespaceRepository
	event          repository.EventRepository
	job            repository.JobRepository
	cronJob        repository.CronJobRepository
	pv             repository.PersistentVolumeRepository
	pvc            repository.PersistentVolumeClaimRepository
	resourceQuota  repository.ResourceQuotaRepository
	limitRange     repository.LimitRangeRepository
	networkPolicy  repository.NetworkPolicyRepository
	serviceAccount repository.ServiceAccountRepository
	generic        repository.GenericRepository
}

// initRepositories 初始化所有 Repository
// 每个 Repository 封装对应 K8s 资源的 CRUD 操作
func initRepositories(client sdkpkg.K8sClient) *repositories {
	return &repositories{
		pod:            k8srepo.NewPodRepository(client),
		node:           k8srepo.NewNodeRepository(client),
		deployment:     k8srepo.NewDeploymentRepository(client),
		statefulSet:    k8srepo.NewStatefulSetRepository(client),
		daemonSet:      k8srepo.NewDaemonSetRepository(client),
		replicaSet:     k8srepo.NewReplicaSetRepository(client),
		service:        k8srepo.NewServiceRepository(client),
		ingress:        k8srepo.NewIngressRepository(client),
		configMap:      k8srepo.NewConfigMapRepository(client),
		secret:         k8srepo.NewSecretRepository(client),
		namespace:      k8srepo.NewNamespaceRepository(client),
		event:          k8srepo.NewEventRepository(client),
		job:            k8srepo.NewJobRepository(client),
		cronJob:        k8srepo.NewCronJobRepository(client),
		pv:             k8srepo.NewPersistentVolumeRepository(client),
		pvc:            k8srepo.NewPersistentVolumeClaimRepository(client),
		resourceQuota:  k8srepo.NewResourceQuotaRepository(client),
		limitRange:     k8srepo.NewLimitRangeRepository(client),
		networkPolicy:  k8srepo.NewNetworkPolicyRepository(client),
		serviceAccount: k8srepo.NewServiceAccountRepository(client),
		generic:        k8srepo.NewGenericRepository(client),
	}
}

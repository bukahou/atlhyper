// Package atlhyper_master Master V2 核心包
//
// 本包提供 Master 的启动器，负责:
//   - 初始化所有依赖 (Store, CommandBus, Database, Processor, Query, CommandService, AgentSDK, Gateway)
//   - 依赖注入和组装
//   - 生命周期管理 (启动、运行、停止)
//
// 架构设计:
//   - 外部访问: Gateway → Query（读取）/ CommandService（写入）→ Store / CommandBus
//   - 内部处理: AgentSDK → Processor → Store; AgentSDK → CommandBus
//   - Gateway 禁止直接访问 Store
//
// 使用方式:
//
//	config.LoadConfig()
//	master, err := atlhyper_master.NewMaster()
//	master.Run(ctx)
package atlhyper_master

import (
	"AtlHyper/atlhyper_master/capacity"
	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/code/codelocate/imagemeta"
	"AtlHyper/atlhyper_master/code/codelocate/live"
	"AtlHyper/atlhyper_master/detect/alertcond"
	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/detect/hosthealth"
	"AtlHyper/atlhyper_master/intake/hourstats"
	"AtlHyper/atlhyper_master/machines"
	"AtlHyper/atlhyper_master/resolve/actions"
	"AtlHyper/atlhyper_master/resolve/incidentflow"
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/api/gateway"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/api/operations"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/auth/accountmail"
	"AtlHyper/atlhyper_master/auth/externallogin"
	"AtlHyper/atlhyper_master/auth/localaccounts"
	"AtlHyper/atlhyper_master/auth/programaccess"
	"AtlHyper/atlhyper_master/auth/session"
	"AtlHyper/atlhyper_master/changes/record"
	"AtlHyper/atlhyper_master/changes/releasecompare"
	"AtlHyper/atlhyper_master/intake/agentsdk"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/intake/persist"
	"AtlHyper/atlhyper_master/intake/processor"
	"AtlHyper/atlhyper_master/investigate/investigation"
	"AtlHyper/atlhyper_master/notify"
	"AtlHyper/atlhyper_master/onboard/conformance"
	"AtlHyper/atlhyper_master/resolve/postmortem"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/self/selfprofile"
	"AtlHyper/atlhyper_master/self/telemetry"
	"AtlHyper/atlhyper_master/services/profiles"
	"AtlHyper/atlhyper_master/services/servicememory"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
)

var log = logger.Module("Master")

// conditionHistoryTimeout 告警条件回放时，每条历史查询指令最多等多久（7 天的历史在 ClickHouse 里聚合）
const conditionHistoryTimeout = 30 * time.Second

// imageMetaRequestTimeout 读镜像仓库时每个 HTTP 请求的超时（含取匿名令牌）
const imageMetaRequestTimeout = 10 * time.Second

// Master 是 Master V2 的主结构体
type Master struct {
	store        datahub.Store
	bus          mq.CommandBus
	database     *database.DB
	recurJournal database.RecurrenceJournal // 复发日志（主库旁边另一个 SQLite 文件）；打不开时为 nil
	processor    processor.SnapshotProcessor
	service      service.Service
	agentSDK     *agentsdk.Server
	gateway      *gateway.Server
	// externalLogin 外部登录；没启用时为 nil
	externalLogin *externallogin.ExternalLogin
	localAccounts *localaccounts.LocalAccounts
	programs      *programaccess.ProgramAccess // 成员连着的外部程序（经 MCP）
	machines      *machines.Service            // 不在 K8s 里的机器
	selfProfile   *selfprofile.Server          // 自己的剖析端口；MASTER_PPROF_PORT 为 0 时不开
	eventPersist  *persist.EventPersistService
	alertManager  notify.AlertManager
	// AIOps 引擎与它的分析（事件变化触发的后台分析）
	aiopsEngine   aiops.Engine
	aiopsEnricher *investigation.Enricher
	// 只增不减的数据定期按保留期清理
	retentionJobs []retentionJob
	lostResults   *operations.CommandService // 把执行结果没记下来的指令在历史里记为结果未知（启动时与之后每分钟）
	planner       *actions.PlanService
	profileHints  *actions.ProfileSuggester // 服务慢而 CPU 不高时建议抓一次协程剖析
	conditions    *alertcond.Service
	postmortems   *postmortem.Service
	capacity      *capacity.Service
	health        *hosthealth.Book
	errorGroups   *errorgroups.Service
	hourStats     *hourstats.Service
	releaseWatch  *releasecompare.Watcher
	telemetry     *telemetry.Provider

	// 链路服务名与 Deployment 的对应（Master 记下并存库），快照进 DataHub 之前补进去
	serviceWorkloads servicememory.Memory

	// 代码来源：镜像标注的缓存（启动时读回）与后台任务（版本历史、读镜像标注）
	imageMeta     *imagemeta.Cache
	codeRefresher *codelocate.Refresher
}

// startupParts 打开任何资源之前就定下来的
type startupParts struct {
	startedAt     time.Time
	agentEntry    agentEntrySettings
	location      *time.Location // 运维时区
	telemetry     *telemetry.Provider
	agentAuth     *agentsdk.AuthStatusTracker
	agentProtocol *agentsdk.ProtocolStatusTracker
}

// readStartup 配置写错的在这里就启动失败
func readStartup(cfg *config.AppConfig) (startupParts, error) {
	startedAt := time.Now()

	// 校验 Agent 入口配置：认证模式写错时在打开任何资源之前就失败
	agentEntry, err := resolveAgentEntrySettings(cfg.AgentSDK)
	if err != nil {
		return startupParts{}, fmt.Errorf("Station 入口配置无效: %w", err)
	}
	// 运维时区写错同样启动即失败（不静默退回 UTC）
	opsLocation, err := cfg.Server.Location()
	if err != nil {
		return startupParts{}, err
	}
	// AtlHyper 自己的链路（OTLP，经采集器进 ClickHouse）；没配导出地址时不导出
	tel, err := telemetry.Setup(context.Background(), cfg.Telemetry)
	if err != nil {
		return startupParts{}, fmt.Errorf("初始化 OpenTelemetry: %w", err)
	}

	// 各集群最近一次上报是否带了有效令牌：Agent 入口写，集群管理页读
	agentAuthStatus := agentsdk.NewAuthStatusTracker()
	// 各集群代理的协议版本与因版本被拒的情况：Agent 入口写，集群管理页读
	agentProtocolStatus := agentsdk.NewProtocolStatusTracker(time.Now)

	return startupParts{startedAt: startedAt, agentEntry: agentEntry, location: opsLocation, telemetry: tel, agentAuth: agentAuthStatus, agentProtocol: agentProtocolStatus}, nil
}

// moduleParts 各个入口（页面与接口、Station、通知、AI 工具）下面的全部模块，入口要什么从这里取
type moduleParts struct {
	storageParts
	accessParts
	detectionParts
	intakeParts
	stationReadParts
	investigatingParts
	watchingParts
}

// newModules 一段造好了才轮到下一段：后一段要用的，写在它的参数里
func newModules(cfg *config.AppConfig, opsLocation *time.Location) (moduleParts, error) {
	data, err := openStorage(cfg)
	if err != nil {
		return moduleParts{}, err
	}
	access, err := newAccess(cfg, data)
	if err != nil {
		return moduleParts{}, err
	}

	// 种子 AI Provider（从环境变量自动创建，仅首次无数据时生效）
	if err := database.SeedAIProvider(context.Background(), data.db, database.AIProviderSeed(cfg.AI.Seed)); err != nil {
		log.Warn("AI Provider 种子初始化失败", "err", err)
	}

	detection, err := newDetection(cfg, data)
	if err != nil {
		return moduleParts{}, err
	}
	intake := newIntake(data, access.machines, detection)
	reads := newStationReads(data, detection.engine)
	investigating := newInvestigating(cfg, opsLocation, data, detection.engine, reads)
	watching := newWatching(cfg, data, access.machines, detection, reads, investigating)

	return moduleParts{data, access, detection, intake, reads, investigating, watching}, nil
}

// NewMaster 创建并初始化 Master 实例
func NewMaster() (*Master, error) {
	cfg := &config.GlobalConfig
	startup, err := readStartup(cfg)
	if err != nil {
		return nil, err
	}
	modules, err := newModules(cfg, startup.location)
	if err != nil {
		return nil, err
	}

	services := newServices(cfg, startup, modules)

	agentServer := newAgentServer(cfg, startup, modules)
	alertMgr, err := newNotifier(cfg, startup.location, modules)
	if err != nil {
		return nil, err
	}

	ghClient, codeHost := newGitHubReads(cfg, modules.db)
	tools, err := newAITools(cfg, modules, services, codeHost)
	if err != nil {
		return nil, err
	}

	// 11.2 MCP 入口（可选），与网页同一个端口
	var mcpEntry gateway.MCPEntry
	if modules.programs.Enabled() {
		if mcpEntry, err = newMCPServer(cfg, services.facade, modules.db, modules.programs, modules.aiService.Tools(), tools.base); err != nil {
			return nil, err
		}
	}

	// 12. 初始化 Gateway
	// 12.1 外部登录（可选）
	externalLogin, err := newExternalLogin(cfg, modules.db, services.facade, services.members.SignOutEverywhere, modules.sessions)
	if err != nil {
		return nil, err
	}

	// 事件处理流程（A3）：转交对象要有处理事件的权限（取自网关的权限表）；认领、转交、放手各发一条说明
	incidentFlow := incidentflow.NewIncidentFlow(modules.db.IncidentOwners, modules.db.AIOpsIncident, modules.db.User, func(role int) bool {
		return middleware.Allowed(role, middleware.PermIncidentManage)
	})
	incidentFlow.SubscribeActivity(alertMgr.OnIncidentActivity)

	if cfg.Server.ClientIPHeader == "" {
		log.Warn("未配置 MASTER_GATEWAY_CLIENT_IP_HEADER：审计记录的地址与按地址限流只能看到入口代理，所有客户端共用一个限流额度")
	}
	gw := gateway.NewServer(gateway.Config{
		MCP:                mcpEntry,
		Programs:           modules.programs,
		Machines:           modules.machines,
		Port:               cfg.Server.GatewayPort,
		Service:            services.facade,
		Sessions:           modules.sessions,
		Database:           modules.db,
		AIService:          modules.aiService,
		AnalyzeTrigger:     modules.enricher,
		GitHubClient:       ghClient,
		ExternalLogin:      externalLogin,
		LocalAccounts:      modules.localAccounts,
		NotifyTester:       alertMgr, // 接收人测试发送走网关（同一套权限与审计）
		Planner:            modules.planner,
		Autonomy:           modules.autonomy,
		WritingLanguage:    modules.writingLanguage,
		Conditions:         modules.conditions,
		Capacity:           modules.capacity,
		ErrorGroups:        modules.errorGroups,
		CodeChanges:        tools.codeChanges,
		CodeSources:        tools.codeSources,
		CodeLocate:         tools.codeSources,
		Profiles:           modules.profiles,
		Detectors:          modules.detectors,
		Probes:             modules.probes,
		PlatformHealth:     modules.platformHealth,
		Environment:        tools.environment,
		EntryPaths:         modules.entryPaths,
		Postmortems:        modules.postmortems,
		IncidentFlow:       incidentFlow,
		NewUsuals:          modules.engine,
		PodMetrics:         modules.podMetrics,
		AgentQueries:       modules.queries,
		ConformanceRecheck: conformance.NewRechecker(modules.commands, nil).WithMemory(modules.conformance).WithCodeSources(tools.codeSources),
		AuditRetention:     cfg.Database.AuditRetention,

		ConversationRetention: cfg.Database.AIConversationRetention,
		OwnAITools:            ownAITools(cfg, modules.aiService.Tools().Names(), modules.programs.Enabled(), modules.db.AIToolStats),
	})
	log.Info("Gateway 初始化完成", "port", cfg.Server.GatewayPort)

	return &Master{
		store:         modules.store,
		bus:           modules.bus,
		database:      modules.db,
		recurJournal:  modules.recurJournal,
		processor:     modules.processor,
		service:       services.facade,
		agentSDK:      agentServer,
		gateway:       gw,
		externalLogin: externalLogin,
		localAccounts: modules.localAccounts,
		programs:      modules.programs,
		machines:      modules.machines,
		selfProfile:   selfprofile.NewSelfProfileServer(cfg.Server.PprofPort),
		eventPersist:  modules.eventPersist,
		alertManager:  alertMgr,
		aiopsEngine:   modules.engine,
		aiopsEnricher: modules.enricher,
		planner:       modules.planner,
		profileHints:  modules.profileHints,
		conditions:    modules.conditions,
		postmortems:   modules.postmortems,
		capacity:      modules.capacity,
		health:        modules.health,
		errorGroups:   modules.errorGroups,
		hourStats:     modules.hourStats,
		releaseWatch:  services.releaseWatch,
		telemetry:     startup.telemetry,

		serviceWorkloads: modules.serviceWorkloads,
		imageMeta:        modules.imageMeta,
		codeRefresher:    modules.codeRefresher,

		lostResults: modules.commands,

		retentionJobs: append(hourStatsRetention(modules.hourStats), []retentionJob{
			{name: "已结束（退出、作废、过期）的登录会话", keep: session.EndedRetention, purge: modules.db.AuthSessions.DeleteEndedBefore},
			{name: "给成员寄的信寄成没有", keep: accountmail.Retention, purge: modules.db.AccountMail.DeleteBefore},
			{name: "指令历史", keep: cfg.Database.CommandHistoryRetention, purge: modules.commands.PurgeHistoryBefore},
			{name: "审计记录", keep: cfg.Database.AuditRetention, purge: modules.db.Audit.DeleteBefore},
			{name: "已恢复的 AIOps 事件", keep: cfg.Database.AIOpsIncidentRetention, purge: modules.db.AIOpsIncident.DeleteResolvedBefore},
			// 挂在事件上的方案随事件删；不挂的（容量页、手动建的）按同一个保留期、从方案自己结束时算
			{name: "不挂在事件上的方案", keep: cfg.Database.AIOpsIncidentRetention, purge: modules.planner.PurgeDetachedBefore},
			{name: "AI 分析报告", keep: cfg.Database.AIReportRetention, purge: modules.db.AIReport.DeleteBefore},
			// AI 读到的内容档原文：到期只清内容、行保留（工具调用与结果要成对）
			{name: "AI 对话工具结果原文", keep: cfg.Database.AIToolResultRetention, purge: modules.db.AIMessage.ClearToolContentBefore},
			{name: "AI 调查步骤摘要", keep: cfg.Database.AIToolResultRetention, purge: modules.db.AIReport.ClearStepContentBefore},
			// 对话从最后一次提问算：还在用的对话不会因为建得早被删
			{name: "AI 对话", keep: cfg.Database.AIConversationRetention, purge: modules.db.AIConversation.DeleteInactiveBefore},
			{name: "变更记录", keep: record.Keep, purge: modules.db.ChangeEvents.DeleteBefore},
			{name: "剖析结果", keep: profiles.Retention, purge: modules.db.Profile.DeleteBefore},
			{name: "工作负载的版本历史", keep: live.HistoryRetention, purge: modules.db.CodeLocate.DeleteWorkloadRevisionsSeenBefore},
		}...),
	}, nil
}

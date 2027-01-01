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
	"AtlHyper/atlhyper_master/code/codechanges"
	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/code/codehost/githubhost"
	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/code/codelocate/imagemeta"
	"AtlHyper/atlhyper_master/code/codelocate/live"
	"AtlHyper/atlhyper_master/detect/alertcond"
	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/detect/hosthealth"
	"AtlHyper/atlhyper_master/intake/hourstats"
	aitools "AtlHyper/atlhyper_master/investigate/ai/tools"
	"AtlHyper/atlhyper_master/machines"
	"AtlHyper/atlhyper_master/resolve/actions"
	"AtlHyper/atlhyper_master/resolve/incidentflow"
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/api/gateway"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/api/operations"
	"AtlHyper/atlhyper_master/api/query"
	incidentsquery "AtlHyper/atlhyper_master/api/query/incidents"
	infraquery "AtlHyper/atlhyper_master/api/query/infra"
	settingsquery "AtlHyper/atlhyper_master/api/query/settings"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/auth/accountmail"
	"AtlHyper/atlhyper_master/auth/externallogin"
	"AtlHyper/atlhyper_master/auth/localaccounts"
	"AtlHyper/atlhyper_master/auth/programaccess"
	"AtlHyper/atlhyper_master/auth/session"
	"AtlHyper/atlhyper_master/changes/record"
	"AtlHyper/atlhyper_master/changes/releasecompare"
	"AtlHyper/atlhyper_master/code/github"
	"AtlHyper/atlhyper_master/intake/agentsdk"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/intake/persist"
	"AtlHyper/atlhyper_master/intake/processor"
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/investigation"
	"AtlHyper/atlhyper_master/notify"
	"AtlHyper/atlhyper_master/onboard/conformance"
	"AtlHyper/atlhyper_master/resolve/postmortem"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/self/selfprofile"
	"AtlHyper/atlhyper_master/self/telemetry"
	"AtlHyper/atlhyper_master/services/profiles"
	"AtlHyper/atlhyper_master/services/runtimeview"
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

	// 8. 初始化 Query（读取路径）— 全部依赖通过构造函数注入
	q := query.NewQueryService(query.QueryServiceDeps{
		Machines:   infraquery.MachineDeps{Registry: modules.machines, PublicURL: cfg.Server.PublicURL, Disks: modules.capacity, Health: modules.health},
		AIToolView: toolbase.ViewPolicy{ContentRetention: cfg.Database.AIToolResultRetention},
		About:      settingsquery.AboutDeps{SchemaVersion: modules.db.SchemaVersion, StartedAt: startup.startedAt},
		LogGaps:    modules.logGaps, Clocks: modules.clocks, Telemetry: modules.telemetryGaps, ChangeEventRepo: modules.db.ChangeEvents, WatchStart: modules.db.ClusterWatch,
		ActionPlanRepo: modules.db.ActionPlans, LongHistory: modules.hourStats,

		// 故障链证据在快照之外的几样数：探测、经 Agent 的接口与语句统计和日志、剖析、容量
		Evidence: incidentsquery.EvidenceSources{ProbeHosts: modules.probes, Agent: modules.evidence, Errors: modules.errorGroups,
			Profiles: modules.profiles, Rightsizing: modules.capacity, PlanProfiles: modules.profiles, Programs: modules.evidence},

		ServiceColors:      modules.serviceColors,
		IncidentOwnerRepo:  modules.db.IncidentOwners,
		AlertConditionRepo: modules.db.AlertConditions,
		ConditionTargets:   modules.conditions,
		PostmortemRepo:     modules.db.Postmortems,
		DeliveryRepo:       modules.db.NotifyDelivery,
		PodSeries:          modules.podMetrics,
		ProbeSeries:        modules.probes,
		EntryPaths:         modules.entryPaths,
		History:            modules.evidence,
		ProbeStatus:        modules.probes,
		ProbeList:          modules.probes,
		RuntimeSeries:      runtimeview.NewRuntimeReader(modules.queries),
		ErrorGroups:        modules.errorGroups,
		ErrorGroupNames:    modules.errorGroups,
		Store:              modules.store,
		Bus:                modules.bus,
		EventRepo:          modules.db.Event,
		SLORepo:            modules.db.SLO,
		AIOpsEngine:        modules.engine,
		AIOpsAI:            modules.enricher,
		AdminRepos: query.AdminRepos{
			Audit:      modules.db.Audit,
			Command:    modules.db.Command,
			AIProvider: modules.db.AIProvider, AIKey: modules.db.AIKey,
			AIModel:  modules.db.AIModel,
			AIBudget: modules.db.AIRoleBudget,
			AIReport: modules.db.AIReport,
		},
		GitHubRepos: settingsquery.GitHubRepos{
			GitHubInstall: modules.db.GitHubInstall,
		},
		UserRepo:     modules.db.User,
		IdentityRepo: modules.db.UserIdentity, LocalAccounts: modules.localAccounts,

		ClusterRepo:       modules.db.Cluster,
		ClusterAuthStatus: startup.agentAuth,
		ClusterProtocol:   startup.agentProtocol,

		NotifyRepos: settingsquery.NotifyRepos{
			Policy: modules.db.NotifyPolicy, Deliveries: modules.db.NotifyDelivery,
			Receivers: modules.db.NotifyReceiver, Rules: modules.db.NotifyRule, Silences: modules.db.NotifySilence,
			SMTP: modules.db.NotifySMTP, AccountMails: modules.db.AccountMail, Windows: modules.db.MaintenanceWindows, Clusters: modules.db.Cluster,
		},

		ServiceAccountRepo: modules.db.ServiceAccount,
		APITokenRepo:       modules.db.APIToken,
	})
	modules.errorGroups.SetIncidentProgress(q) // 错误详情里挂着的那起事件查到哪一步
	modules.enricher.SetChanges(q)             // 上一份调查结论之后有没有新的变更：没有新证据时自动深度分析沿用它
	log.Info("查询层初始化完成")

	// SLO、GitHub 集成的写入服务
	sloOps, githubOps := operations.NewSLOService(modules.db.SLO), operations.NewGitHubService(modules.db.GitHubInstall)

	// 初始化成员管理的写入服务
	userOps := newMemberService(cfg, modules.db, modules.sessions, modules.localAccounts, modules.programs, modules.accountMail)

	// 初始化集群注册表写入服务（登记、签发 Agent 令牌）
	clusterRegistryOps := operations.NewClusterRegistryService(modules.db.Cluster)

	// 初始化通知设置写入服务（策略、接收人、发件设置、路由规则、静默）
	notifyOps := operations.NewNotifyService(operations.NotifyRepos{
		Policy: modules.db.NotifyPolicy, Receivers: modules.db.NotifyReceiver, Rules: modules.db.NotifyRule, Silences: modules.db.NotifySilence,
		SMTP: modules.db.NotifySMTP, Windows: modules.db.MaintenanceWindows,
	}, recentIdentity(cfg, modules.sessions))

	// 初始化服务账号写入服务（新建、修改、删除账号，签发与吊销访问令牌）
	serviceAccountOps := operations.NewServiceAccountService(modules.db.ServiceAccount, modules.db.APIToken, recentIdentity(cfg, modules.sessions))

	// 组合统一 Service
	svc := service.NewService(q, modules.commands, modules.adminOps, sloOps, githubOps, userOps, clusterRegistryOps, notifyOps, serviceAccountOps)

	releaseWatch := watchReleases(modules.changes, svc, modules.db, modules.store, modules.queries, modules.hourStats)

	// 9. 初始化 AgentSDK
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

	// 10. 初始化通知模块：告警来源（事件变化、Agent 心跳、K8s 事件）→ 管道 → 发送
	alertMgr, err := notify.NewAlertManager(notifierConfig(cfg, modules.db, modules.engine, modules.store, modules.detectors, modules.telemetryGaps, modules.clocks, modules.nodeAgents, missedTroubles(modules.queries, modules.hourStats), startup.location, modules.writingLanguage))
	if err != nil {
		return nil, fmt.Errorf("failed to init alert manager: %w", err)
	}
	// 事件变化交给通知模块。回调只入队：引擎拿着事件写入队列的锁时调用它
	modules.enricher.SetNotifyPolicy(alertMgr) // 起草复盘时这起事件适用的通知策略（从通知的实际配置渲染）
	modules.engine.SubscribeTransitions(alertMgr.OnIncidentTransition)
	modules.engine.SubscribeLinks(alertMgr.OnIncidentLink)
	modules.engine.SubscribeImpacts(alertMgr.OnIncidentImpacts) // 被连带的对象写进源头那条的影响范围
	modules.engine.SubscribeCoGroups(alertMgr.OnIncidentCoGroup)
	// 方案在等人批准、有了结果、3 档自己执行时发一条说明（跟着事件告警的路由）
	modules.planner.SubscribeActivity(alertMgr.OnIncidentActivity)
	log.Info("通知模块初始化完成")

	// 11. 初始化 GitHub Client（可选，未配置则跳过）
	var ghClient github.Client
	if cfg.GitHub.AppID > 0 && cfg.GitHub.PrivateKeyPath != "" {
		var err error
		ghClient, err = github.NewClient(github.Config{
			AppID:          cfg.GitHub.AppID,
			AppSlug:        cfg.GitHub.AppSlug,
			PrivateKeyPath: cfg.GitHub.PrivateKeyPath,
		})
		if err != nil {
			log.Warn("GitHub Client 初始化失败，GitHub 集成不可用", "err", err)
		} else {
			// 从数据库恢复 Installation ID
			inst, _ := modules.db.GitHubInstall.Get(context.Background())
			if inst != nil {
				if setter, ok := ghClient.(interface{ SetInstallationID(int64) }); ok {
					setter.SetInstallationID(inst.InstallationID)
				}
				log.Info("GitHub Client 初始化完成", "installationID", inst.InstallationID)
			} else {
				log.Info("GitHub Client 初始化完成（未连接）")
			}
		}
	}
	// 读仓库（目录树、文件、追溯、提交、比较、搜索）：GitHub 实现 + 按内容寻址的缓存与每次请求的调用上限
	var codeHost codehost.CodeHost
	if ghClient != nil {
		host, err := githubhost.NewGitHubCodeHost(ghClient.InstallationHTTPClient(), githubhost.Options{})
		if err != nil {
			log.Warn("读仓库的客户端初始化失败，代码相关功能不可用", "err", err)
		} else {
			codeHost = codehost.NewCachedCodeHost(host)
		}
	}

	// 11.1 注册 AI 工具（定义都在 investigate/ai/tools；可选依赖缺失的工具不注册，清单里也就没有它）
	environmentCheck := newEnvironmentCheck(modules.db, modules.store, q, modules.probes, modules.machines) // 页面与 AI 的 query_environment 同一份
	toolDeps := aitools.Deps{
		EntryPaths:  modules.entryPaths,
		Clusters:    svc,
		Overview:    svc,
		Commands:    modules.hourStats, // 按时间窗查服务统计时与服务页同一份数；其余原样下发
		ToolTimeout: cfg.AI.ToolTimeout,
		AIOps:       modules.engine,
		SummarizeIncident: func(ctx context.Context, incidentID string) (any, error) {
			return modules.enricher.Summarize(ctx, incidentID)
		},
		Snapshots: modules.store,
		Events:    modules.db.Event,
		Changes:   svc,
		Chains:    svc,
		Pods:      modules.podMetrics,
		SLORoutes: svc,
		// describe ConfigMap：与页面 ConfigMap 详情同一个查询
		ConfigMaps: svc,
		// 页面已有结论的同一个出处
		SLOView: svc, History: svc,
		Errors:   modules.errorGroups,
		Capacity: modules.capacity,
		Nodes:    svc, Machines: svc, Middleware: svc, Platform: modules.platformHealth, Environment: environmentCheck,
		Services: svc, ServiceHours: modules.hourStats,
		Incidents:         svc,
		IncidentsOverview: svc,
		Releases:          releasecompare.NewReleaseComparer(releasecompare.Deps{Snapshots: svc, Changes: svc, APM: modules.queries}),
		Plans:             modules.planner,
		Probes:            modules.probes,
	}
	// 代码改动（错误详情、变更时间线）：读哪些仓库与 AI 的代码工具同一份范围（公开的 + 名单里的私有仓库）
	// 代码来源（设置 · 代码来源、服务详情、AI 的 code_source、代码改动同一份）：仓库能不能读与 AI 的代码工具同一份范围
	codeLocateDeps := codelocate.Deps{Snapshots: modules.store, Registrations: modules.db.CodeRegistrations, Images: modules.imageMeta, History: modules.db.CodeLocate, Errors: modules.errorGroups}
	var ghScope *aitools.GitHubRepoScope
	if codeHost != nil {
		// GitHub 工具只读公开仓库 + 显式列入白名单的私有仓库
		ghScope = aitools.NewGitHubRepoScope(codeHost, cfg.AI.GitHubPrivateRepos)
		codeLocateDeps.Readability, codeLocateDeps.Visibility, codeLocateDeps.Code = ghScope, ghScope, codeHost
	}
	codeSources := codelocate.NewCodeLocator(codeLocateDeps)
	toolDeps.CodeSources, toolDeps.CodeLocator = codeSources, codeSources
	// 调查与复盘的上下文多「代码位置」一节（挂在事件上的错误由后端先对到代码）；交报告时按同一份代码托管核对代码位置
	modules.enricher.SetCodeLocations(codeSources, modules.errorGroups, codeHost)
	q.ConformanceQuery.SetCodeSources(codeSources) // 接入体检的「代码来源」一项
	codeChanges := codechanges.NewCodeChangeService(codechanges.Deps{Sources: codeSources, Changes: svc, Snapshots: modules.store})
	if codeHost != nil {
		codeChanges = codechanges.NewCodeChangeService(codechanges.Deps{GitHub: codeHost, Scope: ghScope, Sources: codeSources, Changes: svc, Snapshots: modules.store})
		toolDeps.GitHub = codeHost
		toolDeps.GitHubScope = ghScope
	}
	aitools.Register(modules.aiService.Tools(), toolDeps)
	// AI 工具底座：对话、深度分析、复盘起草、MCP 调工具的唯一门（权限、敏感上限、审计、下发者、留存都在那一处）
	toolBase, err := toolbase.NewToolBase(modules.aiService.Tools(), modules.db.Audit, toolbase.Options{ContentRetention: cfg.Database.AIToolResultRetention, TestTools: cfg.TestTools.List()})
	if err != nil {
		return nil, fmt.Errorf("初始化 AI 工具底座: %w", err)
	}
	modules.aiService.SetToolBase(toolBase)
	modules.enricher.SetTools(toolBase) // 初步看法的材料：退出过的容器最后的日志
	// 回答旁「引用的数据」与「你还可以」：快照里的现值与曲线、事件状态、有没有等批准的方案
	modules.aiService.SetRefResolver(aitools.NewRefResolver(modules.store, modules.engine, modules.planner, modules.podMetrics))
	modules.aiService.SetErrorGroupNames(modules.errorGroups) // 步骤里按指纹查错误时写这种错误的名字
	log.Info("AI 工具注册完成", "tools", modules.aiService.Tools().Names())

	// 11.2 MCP 入口（可选），与网页同一个端口
	var mcpEntry gateway.MCPEntry
	if modules.programs.Enabled() {
		if mcpEntry, err = newMCPServer(cfg, svc, modules.db, modules.programs, modules.aiService.Tools(), toolBase); err != nil {
			return nil, err
		}
	}

	// 12. 初始化 Gateway
	// 12.1 外部登录（可选）
	externalLogin, err := newExternalLogin(cfg, modules.db, svc, userOps.SignOutEverywhere, modules.sessions)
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
		Service:            svc,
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
		CodeChanges:        codeChanges,
		CodeSources:        codeSources,
		CodeLocate:         codeSources,
		Profiles:           modules.profiles,
		Detectors:          modules.detectors,
		Probes:             modules.probes,
		PlatformHealth:     modules.platformHealth,
		Environment:        environmentCheck,
		EntryPaths:         modules.entryPaths,
		Postmortems:        modules.postmortems,
		IncidentFlow:       incidentFlow,
		NewUsuals:          modules.engine,
		PodMetrics:         modules.podMetrics,
		AgentQueries:       modules.queries,
		ConformanceRecheck: conformance.NewRechecker(modules.commands, nil).WithMemory(modules.conformance).WithCodeSources(codeSources),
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
		service:       svc,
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
		releaseWatch:  releaseWatch,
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

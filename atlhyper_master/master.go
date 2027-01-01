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
	"AtlHyper/atlhyper_master/intake/agentquery"
	"AtlHyper/atlhyper_master/intake/chainsource"
	"AtlHyper/atlhyper_master/intake/clockdiff"
	"AtlHyper/atlhyper_master/intake/hourstats"
	aitools "AtlHyper/atlhyper_master/investigate/ai/tools"
	"AtlHyper/atlhyper_master/machines"
	"AtlHyper/atlhyper_master/resolve/actions"
	"AtlHyper/atlhyper_master/resolve/incidentflow"
	"context"
	"fmt"
	"time"

	"go.opentelemetry.io/otel"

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
	aiopscore "AtlHyper/atlhyper_master/detect/aiops/core"
	aiopsincident "AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/detect/datagap/loggap"
	"AtlHyper/atlhyper_master/detect/datagap/telemetrygap"
	"AtlHyper/atlhyper_master/detect/platformhealth"
	"AtlHyper/atlhyper_master/detect/probes"
	"AtlHyper/atlhyper_master/intake/agentsdk"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/intake/persist"
	"AtlHyper/atlhyper_master/intake/podmetrics"
	"AtlHyper/atlhyper_master/intake/processor"
	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/investigation"
	"AtlHyper/atlhyper_master/notify"
	"AtlHyper/atlhyper_master/onboard/conformance"
	"AtlHyper/atlhyper_master/resolve/postmortem"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/self/selfprofile"
	"AtlHyper/atlhyper_master/self/telemetry"
	"AtlHyper/atlhyper_master/self/writinglang"
	"AtlHyper/atlhyper_master/services/profiles"
	"AtlHyper/atlhyper_master/services/runtimeview"
	"AtlHyper/atlhyper_master/services/servicememory"
	"AtlHyper/atlhyper_master/services/servicenaming"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/codeframe"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
	"AtlHyper/common/selfresource"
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

// NewMaster 创建并初始化 Master 实例
func NewMaster() (*Master, error) {
	startedAt := time.Now()
	cfg := &config.GlobalConfig

	// 0. 校验 Agent 入口配置：认证模式写错时在打开任何资源之前就失败
	agentEntry, err := resolveAgentEntrySettings(cfg.AgentSDK)
	if err != nil {
		return nil, fmt.Errorf("Station 入口配置无效: %w", err)
	}
	// 运维时区写错同样启动即失败（不静默退回 UTC）
	opsLocation, err := cfg.Server.Location()
	if err != nil {
		return nil, err
	}
	// AtlHyper 自己的链路（OTLP，经采集器进 ClickHouse）；没配导出地址时不导出
	tel, err := telemetry.Setup(context.Background(), cfg.Telemetry)
	if err != nil {
		return nil, fmt.Errorf("初始化 OpenTelemetry: %w", err)
	}

	// 各集群最近一次上报是否带了有效令牌：Agent 入口写，集群管理页读
	agentAuthStatus := agentsdk.NewAuthStatusTracker()
	// 各集群代理的协议版本与因版本被拒的情况：Agent 入口写，集群管理页读
	agentProtocolStatus := agentsdk.NewProtocolStatusTracker(time.Now)

	data, err := openStorage(cfg)
	if err != nil {
		return nil, err
	}
	access, err := newAccess(cfg, data)
	if err != nil {
		return nil, err
	}

	// 3.2 种子 AI Provider（从环境变量自动创建，仅首次无数据时生效）
	if err := database.SeedAIProvider(context.Background(), data.db, database.AIProviderSeed(cfg.AI.Seed)); err != nil {
		log.Warn("AI Provider 种子初始化失败", "err", err)
	}

	// 4. 初始化 EventPersistService
	eventPersist := persist.NewEventPersistService(
		data.store,
		data.db.Event,
		persist.EventPersistConfig{
			RetentionDays:   cfg.Event.RetentionDays,
			MaxCount:        cfg.Event.MaxCount,
			CleanupInterval: cfg.Event.CleanupInterval,
			TestTools:       cfg.TestTools.List(),
		},
	)
	log.Info("事件持久化服务初始化完成")

	// 4.1 初始化 SLO 路由映射更新器（仅保留路由映射写入，时序数据已迁移至 OTelSnapshot + ClickHouse）
	sloRouteUpdater := persist.NewRouteUpdater(data.db.SLO)
	log.Info("SLO 路由映射更新器初始化完成")

	// 4.2 自带检测的开关（和平时比、容器出问题、Agent 失联）
	detectors, err := newDetectorSwitches(context.Background(), data.db.NotifyDetector, cfg.DataHub.HeartbeatExpire)
	if err != nil {
		return nil, err
	}

	// 4.3 变更记录：比对前后两份快照（发布、扩缩容、改配置、任务、封锁节点、节点重启）；AIOps 引擎读它比出来的节点重启
	changeRecorder := record.NewChangeRecorder(data.store, data.db.ChangeEvents).WithCommands(data.db.Command).WithNodeBoots(data.db.NodeBoots).WithWorkloadImages(data.db.WorkloadImages).WithWatchStart(data.db.ClusterWatch)

	// 4.4 初始化 AIOps 引擎（复发先记进主库旁边的复发日志，停机时没写进主库的下次启动补写）；计划内的中断（维护时段、停旧起新的发布）不当故障报
	recurJournal, err := openRecurrenceJournal(data.dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open recurrence journal: %w", err)
	}
	telemetryGaps, clocks, nodeAgents := telemetrygap.NewMemory(), clockdiff.NewMemory(), newNodeAgents() // 监控数据断没断：引擎每份快照判一次，通知模块读同一份；各集群、各台节点的时钟差多少；各台节点上的 Agent 断没断
	platformTracker := platformhealth.NewTracker()                                                        // 集群底层：引擎每份快照推进一次，页面与 AI 读最近一次的判断
	var aiopsEngine aiops.Engine
	aiopsEngine = aiopscore.NewEngine(aiopscore.EngineConfig{
		RecurrenceJournal: recurJournal,
		Meter:             otel.Meter(aiopsincident.MeterName),
		Detectors:         detectors,
		Store:             data.store,
		GraphRepo:         data.db.AIOpsGraph,
		BaselineRepo:      data.db.AIOpsBaseline,
		IncidentRepo:      data.db.AIOpsIncident,
		NewUsuals:         data.db.NewUsuals, MemoryTrends: data.db.MemoryTrends,
		NodeReboots: changeRecorder, // 节点不就绪或重启当根因：重启由变更记录器按开机编号比出来
		Releases:    changeRecorder,
		Platform:    platformTracker,
		Telemetry:   telemetryGaps,
		Expected:    interruptionSources(data.db, data.store, changeRecorder),
		// 事件成员的 K8s 事件：测试工具名单前缀的来源不记（与 K8s 事件落库同一份名单）
		TestTools: cfg.TestTools.List(),
	})
	log.Info("AIOps 引擎初始化完成")

	// 4.5 链路服务名与 Deployment 的对应：Deployment 还在就一直记着（Agent 只带最近 7 天的），快照写入之前补进去
	serviceWorkloads := servicememory.NewServiceWorkloadMemory(data.db.TracedServiceWorkloads)
	conformanceMemory := conformance.NewReportMemory().WithStore(data.db.ConformanceReport)
	if err := conformanceMemory.Restore(context.Background()); err != nil {
		log.Warn("接入体检的上一次结果没读回来，等 Station 下一次带", "err", err)
	}
	// 每个服务在页面上是第几种颜色：第一次见到时分好、记进库，要排在补上「见过的服务」之后
	serviceColors := servicenaming.NewColors(data.db.ServiceColors)
	if err := serviceColors.Load(context.Background()); err != nil {
		log.Warn("服务的颜色没读回来，收到快照时再读", "err", err)
	}
	logGaps := loggap.NewGapMemory() // 日志平时最长的空档（日志新鲜度判断流用），只在内存里

	// 4.6 代码来源：按镜像摘要读 OCI 标注（公开镜像匿名读，结果按摘要存库）、每个工作负载跑过哪些摘要；后台每分钟一轮，只读快照
	imageMeta := imagemeta.NewImageMetaCache(imagemeta.NewOCIReader(imageMetaRequestTimeout), data.db.CodeLocate, imagemeta.DefaultLimits)
	codeHistory := live.NewWorkloadHistory(data.db.CodeLocate)
	codeRefresher := codelocate.NewCodeSourceRefresher(data.store, data.store, imageMeta, codeHistory)

	// 5. 初始化 Processor（写入路径）：收下快照就回 Agent，下面几步在后台按集群一份一份做
	proc := processor.NewProcessor(processor.Config{
		Store: data.store,
		// 链路服务名对应、接入体检的完整结果（只带摘要的那几份补成记下的）
		Enricher: processor.ChainEnrichers(serviceWorkloads, serviceColors, conformanceMemory, logGaps, clocks, nodeAgents, access.machines),
		OnSnapshotReceived: func(clusterID string) {
			// 同步事件到数据库
			if err := eventPersist.Sync(clusterID); err != nil {
				log.Error("事件同步失败", "cluster", clusterID, "err", err)
			}
			// 更新 SLO 路由映射（时序数据已迁移，仅保留路由映射更新）
			if err := sloRouteUpdater.Sync(data.store, clusterID); err != nil {
				log.Error("SLO 路由映射更新失败", "cluster", clusterID, "err", err)
			}
			// AIOps 引擎处理
			aiopsEngine.OnSnapshot(clusterID)
			// 变更记录
			changeRecorder.OnSnapshot(clusterID)
		},
		Meter: otel.Meter(processor.MeterName),
	})
	log.Info("数据处理器初始化完成")

	// 6. 初始化 Operations（写入路径，AI Service 依赖 cmdOps）
	cmdOps := operations.NewCommandService(data.bus, data.db.Command, storePresence{store: data.store})
	adminOps := operations.NewAdminService(data.db.AIKey, data.db.AIProvider, data.db.AIRoleBudget)
	log.Info("操作服务初始化完成")

	// 6.1 外部探测：配置存这里（Agent 拉），结果经指令通道查 Agent
	probeSvc := probes.NewProbeService(data.db.ProbeTarget, data.db.ProbeOpened, data.db.SLO, cmdOps, data.store).WithReach(data.db.ProbeAnswered, data.db.ProbeOutside)
	aiopsEngine.SetProbeFailures(probeSvc) // 被连带对象的域名一层：读自带检测已经读到的探测结果，不另查
	// 6.2 入口路径：声明的共用组件存库，网关那一段每次从快照推（集群设置、故障链的变更关联、调查的上下文共用）
	entryPaths := newEntryPaths(data.db, data.store, aiopsEngine)

	// 6.3 Pod 的资源曲线（C2）：经 Agent 取 kubelet 统计；服务详情、故障链的 Pod 一环、回答里的 Pod 卡片共用
	// 长时间范围的链路统计与日志条数由按整点存下的小时合出来，存着的不够用时照旧整段现查
	hourStats := newHourStats(data.db, cmdOps, data.store, aiopsEngine)
	agentQueries := agentquery.NewAgentQueryRunner(hourStats)
	probeSvc.ShareQueries(agentQueries)
	podMetrics := podmetrics.NewPodMetricsService(agentQueries, data.store)

	// 7. 初始化 AI Service（Enricher 依赖 AIService）
	aiService := ai.NewService(
		ai.ServiceConfig{BedrockRegion: cfg.AI.BedrockRegion},
		data.db.AIProvider, data.db.AIModel, data.db.AIRoleBudget,
		data.db.AIConversation, data.db.AIMessage,
	)
	log.Info("AI 服务初始化完成 (动态配置)")

	// 7.1 初始化 AIOps Enricher（通过 ai.AIService 接口调用 LLM，不再直接操作 investigate/llm）
	aiopsEnricher := investigation.NewEnricher(data.db.AIOpsIncident, data.db.AIReport, aiService)
	aiopsEnricher.SetStore(data.store)          // OTel 上下文丰富：读取 OTelSnapshot
	aiopsEnricher.SetPodMetrics(podMetrics)     // 事件 Pod 的内存曲线进调查上下文（没采到时写明）
	aiopsEnricher.SetNodeHistory(agentQueries)  // 调查上下文的节点走势：快照盖不住起点前 2 小时时经 Agent 查节点历史
	aiopsEnricher.SetEventSource(data.db.Event) // 持久化 K8s event 进入分析上下文
	aiopsEnricher.SetTestTools(cfg.TestTools.List())
	// 深度分析报告只有拥有 ai.analyze 的人能看：工具按这一级的权限授权，不多给
	analysisAudience := middleware.MinLevelFor(middleware.PermAIAnalyze)
	aiopsEnricher.SetAnalysisToolPolicy(analysisAudience, func(p string) bool {
		return middleware.Allowed(analysisAudience, middleware.Permission(p))
	})
	aiopsEnricher.SetMaxAutoInvestigations(cfg.AI.MaxAutoInvestigations)
	aiopsEnricher.EnableBackgroundTrigger(data.db.AIRoleBudget, opsLocation)
	aiopsEnricher.SetTimeZone(opsLocation) // 调查与复盘正文里的时间按运维时区写（与页面、通知一致）
	// 后台写作语言：后台调查、复盘起草、后台摘要与通知、邮件都按它（设置 · AI；对话跟提问人的界面语言）
	writingLanguage := writinglang.NewWritingLanguageSettings(data.db.Settings)
	aiopsEnricher.SetWritingLanguage(writingLanguage)
	// 7.2 方案（A1）：分析报告里带类型化改动的建议建成待批准方案；批准后由 Master 下发、观察、没达标改回去。
	// 建不建方案、哪些不等批准由档位（A2）决定；「限制」卡片的几项从各自的出处取
	autonomy := actions.NewAutonomyService(data.db.AIAutonomy, data.db.AIRoleBudget, model.AutonomyLimits{
		MaxRounds: ai.DefaultAnalyzeMaxRounds, MaxToolsPerRound: ai.MaxToolCallsPerRound, ToolTimeoutSeconds: int(cfg.AI.ToolTimeout / time.Second),
		ChatMinLevel: middleware.MinLevelFor(middleware.PermAIChat), MaxAutoInvestigations: cfg.AI.MaxAutoInvestigations,
	})
	ownNamespace := selfresource.K8sNamespaceOr(cfg.Telemetry.PodNamespace)
	autonomy.SetOwnNamespace(ownNamespace)
	aiopsEnricher.SetAutoModelGate(autonomy) // 0 档（只看）：自动摘要、自动调查都不调模型
	agentEvidence := chainsource.NewAgentEvidenceReader(agentQueries)
	planner := actions.NewPlanService(data.db.ActionPlans, cmdOps, data.store, data.db.AIOpsIncident, autonomy, data.db.Audit)
	// 成功条件按事件里出过的信号推（基线定平时上沿），期满时经 Agent 现查服务指标
	planner.SetCriteriaSources(actions.CriteriaSources{Signals: data.db.AIOpsIncident, Baselines: aiopsEngine, Services: agentEvidence})
	planner.SetIncidentTimeline(data.db.AIOpsIncident) // 批准、执行完成与结果记进事件时间线
	planner.SetCommandRecords(data.db.Command)         // 结果没回来的重启期满时、主控重启后接手时按指令号核对指令历史
	// 调查给的方案按改动的对象挂到它自己的事件；新结论按报告认这起事件的调查更早给的方案
	planner.SetIncidentRouting(actions.IncidentRouting{Entities: data.db.AIOpsIncident, Reports: data.db.AIReport})
	// 自动执行前核对对象与事件有没有关系（后端自己的记录与依赖图），另拦系统命名空间与调到 0
	planner.SetAutoGuard(actions.AutoGuard{Records: data.db.AIOpsIncident, Graph: aiopsEngine, OwnNamespace: ownNamespace})
	aiopsEnricher.SetPlanSink(planner)
	aiopsEnricher.SetPlanSource(planner)          // 事件里的方案（谁批准、改了什么、结果）进调查与复盘起草的上下文
	aiopsEnricher.SetCoGroups(aiopsEngine)        // 同一时刻同一条检测开的几起归成一组：只自动调查代表那一起
	aiopsEnricher.SetLinks(aiopsEngine)           // 拓扑归并的源头与受影响事件写进调查与复盘的上下文
	aiopsEnricher.SetIncidentDetails(aiopsEngine) // 自动深度分析先等一小段，到点按事件详情判断很快自己恢复
	aiopsEngine.SubscribeTransitions(aiopsEnricher.OnIncidentTransition)
	aiopsEngine.SubscribeCoGroups(aiopsEnricher.OnCoGroupMember) // 代表有结论后又有组员加入：自动重查一次
	// 7.3 告警条件（A5）：用户定的线，过线并持续够久就经引擎开立事件（与系统发现的事件走同一条路）
	conditions := alertcond.NewConditionService(data.db.AlertConditions, aiopsEngine, data.store)
	aiopsEngine.SetConditionClearing(conditions)           // 条件与自带检测开的事件「已回落、确认中」与状态机的同一个判断（事件页、通知、自动调查）
	conditions.SetHistory(cmdOps, conditionHistoryTimeout) // 回放「过去 7 天会触发几次」经 Agent 查历史
	conditions.SetProbes(probeSvc)                         // 探测条件：各域名的最新状态与回放用的分桶结果
	conditions.SetExpected(aiopsEngine)                    // 要开事件时，先问是不是计划内的中断
	conditions.SetMachines(access.machines)                // 自带检测「机器没有声音了」
	conditions.SetDetectors(detectors, data.store)         // 自带检测「从外面打不开」「证书快到期」：按路由里的域名各一条隐含的条件，开事件
	// 7.3.1 容量（S6）：几小时算一次多久用完、申请的和实际用的；「生成方案」交给方案服务
	health := hosthealth.NewBook(data.store, data.db.CapacityResult)
	capacitySvc := capacity.NewCapacityService(data.db.CapacityResult, cmdOps, data.store, data.store, planner, aiopsEngine, capacity.Config{Params: model.DefaultCapacityParams()})
	capacitySvc.SetEarlierDays(hourStats)
	wireObjectDetectors(conditions, capacitySvc, health, access.machines, data.store, data.db.Settings)
	// 7.3.2 错误合并（S4）：每分钟经 Agent 查一次刚过去那一段的分组计数，记下每一种与每一回
	errorGroups := errorgroups.NewErrorGroupService(data.db.ErrorGroups, cmdOps, data.store, aiopsEngine, data.store)
	errorGroups.ShareQueries(agentQueries)
	conditions.SetErrors(errorGroups)      // 错误条件：每分钟刷新的次数留在内存里按时间段数，回放按 5 分钟一格取历史
	conditions.SetErrorBriefs(errorGroups) // 错误条件盯的是哪一种（服务、类型、操作）：事件详情与调查的上下文写出来
	errorGroups.SetWatchers(conditions)    // 错误分组反查盯着它的条件开的事件
	aiopsEnricher.SetConditionTargets(conditions)
	aiopsEnricher.SetProbeTargets(probeSvc) // 自带检测开的事件：检测目标的路径、期望与门槛进调查的上下文
	platformHealth := platformhealth.NewService(platformTracker, aiopsEngine)
	aiopsEnricher.SetPlatformHealth(platformHealth) // 节点与入口的事件：集群底层的四行进调查的上下文
	aiopsEnricher.SetEntryPaths(entryPaths)         // 入口事件：从外面到入口经过的组件（自动推的与声明的）进调查的上下文

	// 7.3.3 按需剖析（S3）：帧的归属与错误合并的堆栈同一份规则（codeframe）
	profileSvc := profiles.NewProfileService(data.db.Profile, cmdOps, data.store, profiles.Classifier{
		ClassOf: func(function, file string) string { return string(codeframe.ClassOf(function, file)) },
		IsWait:  codeframe.IsWaitFunction,
	})
	planner.SetProfiles(profileSvc) // 抓剖析的方案批准后经它抓，结果按 plan:<编号> 挂回方案
	// 事件升级、复发时判「服务慢而 CPU 不高」，满足就建议抓一次协程剖析（建方案；回调只入队）
	profileHints := actions.NewProfileSuggester(planner, actions.ProfileSuggestDeps{Policy: autonomy, Signals: data.db.AIOpsIncident,
		Snapshots: data.store, Targets: profileSvc, Baselines: aiopsEngine})
	aiopsEngine.SubscribeTransitions(profileHints.OnTransition)
	// 7.4 复盘（A4）：升级过的事件恢复时补记录，按档位用分析模型自动起草
	postmortems := postmortem.NewPostmortemService(postmortem.Deps{Repo: data.db.Postmortems, Incidents: aiopsEngine, Deliveries: data.db.NotifyDelivery,
		Users: data.db.User, Drafter: aiopsEnricher, Level: autonomy, Reports: data.db.AIReport, TestTools: cfg.TestTools.List()})
	aiopsEngine.SubscribeTransitions(postmortems.OnIncidentTransition)
	log.Info("AIOps Enricher 初始化完成（后台自动分析已启用）")

	// 8. 初始化 Query（读取路径）— 全部依赖通过构造函数注入
	q := query.NewQueryService(query.QueryServiceDeps{
		Machines:   infraquery.MachineDeps{Registry: access.machines, PublicURL: cfg.Server.PublicURL, Disks: capacitySvc, Health: health},
		AIToolView: toolbase.ViewPolicy{ContentRetention: cfg.Database.AIToolResultRetention},
		About:      settingsquery.AboutDeps{SchemaVersion: data.db.SchemaVersion, StartedAt: startedAt},
		LogGaps:    logGaps, Clocks: clocks, Telemetry: telemetryGaps, ChangeEventRepo: data.db.ChangeEvents, WatchStart: data.db.ClusterWatch,
		ActionPlanRepo: data.db.ActionPlans, LongHistory: hourStats,

		// 故障链证据在快照之外的几样数：探测、经 Agent 的接口与语句统计和日志、剖析、容量
		Evidence: incidentsquery.EvidenceSources{ProbeHosts: probeSvc, Agent: agentEvidence, Errors: errorGroups,
			Profiles: profileSvc, Rightsizing: capacitySvc, PlanProfiles: profileSvc, Programs: agentEvidence},

		ServiceColors:      serviceColors,
		IncidentOwnerRepo:  data.db.IncidentOwners,
		AlertConditionRepo: data.db.AlertConditions,
		ConditionTargets:   conditions,
		PostmortemRepo:     data.db.Postmortems,
		DeliveryRepo:       data.db.NotifyDelivery,
		PodSeries:          podMetrics,
		ProbeSeries:        probeSvc,
		EntryPaths:         entryPaths,
		History:            agentEvidence,
		ProbeStatus:        probeSvc,
		ProbeList:          probeSvc,
		RuntimeSeries:      runtimeview.NewRuntimeReader(agentQueries),
		ErrorGroups:        errorGroups,
		ErrorGroupNames:    errorGroups,
		Store:              data.store,
		Bus:                data.bus,
		EventRepo:          data.db.Event,
		SLORepo:            data.db.SLO,
		AIOpsEngine:        aiopsEngine,
		AIOpsAI:            aiopsEnricher,
		AdminRepos: query.AdminRepos{
			Audit:      data.db.Audit,
			Command:    data.db.Command,
			AIProvider: data.db.AIProvider, AIKey: data.db.AIKey,
			AIModel:  data.db.AIModel,
			AIBudget: data.db.AIRoleBudget,
			AIReport: data.db.AIReport,
		},
		GitHubRepos: settingsquery.GitHubRepos{
			GitHubInstall: data.db.GitHubInstall,
		},
		UserRepo:     data.db.User,
		IdentityRepo: data.db.UserIdentity, LocalAccounts: access.localAccounts,

		ClusterRepo:       data.db.Cluster,
		ClusterAuthStatus: agentAuthStatus,
		ClusterProtocol:   agentProtocolStatus,

		NotifyRepos: settingsquery.NotifyRepos{
			Policy: data.db.NotifyPolicy, Deliveries: data.db.NotifyDelivery,
			Receivers: data.db.NotifyReceiver, Rules: data.db.NotifyRule, Silences: data.db.NotifySilence,
			SMTP: data.db.NotifySMTP, AccountMails: data.db.AccountMail, Windows: data.db.MaintenanceWindows, Clusters: data.db.Cluster,
		},

		ServiceAccountRepo: data.db.ServiceAccount,
		APITokenRepo:       data.db.APIToken,
	})
	errorGroups.SetIncidentProgress(q) // 错误详情里挂着的那起事件查到哪一步
	aiopsEnricher.SetChanges(q)        // 上一份调查结论之后有没有新的变更：没有新证据时自动深度分析沿用它
	log.Info("查询层初始化完成")

	// SLO、GitHub 集成的写入服务
	sloOps, githubOps := operations.NewSLOService(data.db.SLO), operations.NewGitHubService(data.db.GitHubInstall)

	// 初始化成员管理的写入服务
	userOps := newMemberService(cfg, data.db, access.sessions, access.localAccounts, access.programs, access.accountMail)

	// 初始化集群注册表写入服务（登记、签发 Agent 令牌）
	clusterRegistryOps := operations.NewClusterRegistryService(data.db.Cluster)

	// 初始化通知设置写入服务（策略、接收人、发件设置、路由规则、静默）
	notifyOps := operations.NewNotifyService(operations.NotifyRepos{
		Policy: data.db.NotifyPolicy, Receivers: data.db.NotifyReceiver, Rules: data.db.NotifyRule, Silences: data.db.NotifySilence,
		SMTP: data.db.NotifySMTP, Windows: data.db.MaintenanceWindows,
	}, recentIdentity(cfg, access.sessions))

	// 初始化服务账号写入服务（新建、修改、删除账号，签发与吊销访问令牌）
	serviceAccountOps := operations.NewServiceAccountService(data.db.ServiceAccount, data.db.APIToken, recentIdentity(cfg, access.sessions))

	// 组合统一 Service
	svc := service.NewService(q, cmdOps, adminOps, sloOps, githubOps, userOps, clusterRegistryOps, notifyOps, serviceAccountOps)

	releaseWatch := watchReleases(changeRecorder, svc, data.db, data.store, agentQueries, hourStats)

	// 9. 初始化 AgentSDK
	agentServer := agentsdk.NewServer(agentsdk.Config{
		Port:           cfg.Server.AgentSDKPort,
		CommandTimeout: cfg.Timeout.CommandPoll,
		Bus:            data.bus,
		Parallel:       agentsdk.ParallelReads{Ops: cfg.AgentReads.PageQueries, AI: cfg.AgentReads.AIQueries},
		Processor:      proc,
		CmdRepo:        data.db.Command,
		Gate:           planner,                 // 方案的指令交给 Agent 之前再核对一次：事件恢复了、自动执行关了的撤掉
		NoteReceipt:    actions.NoteLateReceipt, // 方案已有结论之后才到的回执补记进方案与事件时间线

		AuthMode:         agentEntry.authMode,
		Clusters:         data.db.Cluster,
		AuthStatus:       agentAuthStatus,
		MaxSnapshotBytes: agentEntry.maxSnapshotBytes,
		ProbeTargets:     probeSvc,
		ProtocolStatus:   agentProtocolStatus,
		Machines:         access.machines,
	})
	log.Info("AgentSDK 初始化完成",
		"port", cfg.Server.AgentSDKPort,
		"authMode", agentEntry.authMode,
		"maxSnapshotMB", cfg.AgentSDK.MaxSnapshotMB)

	// 10. 初始化通知模块：告警来源（事件变化、Agent 心跳、K8s 事件）→ 管道 → 发送
	alertMgr, err := notify.NewAlertManager(notifierConfig(cfg, data.db, aiopsEngine, data.store, detectors, telemetryGaps, clocks, nodeAgents, missedTroubles(agentQueries, hourStats), opsLocation, writingLanguage))
	if err != nil {
		return nil, fmt.Errorf("failed to init alert manager: %w", err)
	}
	// 事件变化交给通知模块。回调只入队：引擎拿着事件写入队列的锁时调用它
	aiopsEnricher.SetNotifyPolicy(alertMgr) // 起草复盘时这起事件适用的通知策略（从通知的实际配置渲染）
	aiopsEngine.SubscribeTransitions(alertMgr.OnIncidentTransition)
	aiopsEngine.SubscribeLinks(alertMgr.OnIncidentLink)
	aiopsEngine.SubscribeImpacts(alertMgr.OnIncidentImpacts) // 被连带的对象写进源头那条的影响范围
	aiopsEngine.SubscribeCoGroups(alertMgr.OnIncidentCoGroup)
	// 方案在等人批准、有了结果、3 档自己执行时发一条说明（跟着事件告警的路由）
	planner.SubscribeActivity(alertMgr.OnIncidentActivity)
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
			inst, _ := data.db.GitHubInstall.Get(context.Background())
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
	environmentCheck := newEnvironmentCheck(data.db, data.store, q, probeSvc, access.machines) // 页面与 AI 的 query_environment 同一份
	toolDeps := aitools.Deps{
		EntryPaths:  entryPaths,
		Clusters:    svc,
		Overview:    svc,
		Commands:    hourStats, // 按时间窗查服务统计时与服务页同一份数；其余原样下发
		ToolTimeout: cfg.AI.ToolTimeout,
		AIOps:       aiopsEngine,
		SummarizeIncident: func(ctx context.Context, incidentID string) (any, error) {
			return aiopsEnricher.Summarize(ctx, incidentID)
		},
		Snapshots: data.store,
		Events:    data.db.Event,
		Changes:   svc,
		Chains:    svc,
		Pods:      podMetrics,
		SLORoutes: svc,
		// describe ConfigMap：与页面 ConfigMap 详情同一个查询
		ConfigMaps: svc,
		// 页面已有结论的同一个出处
		SLOView: svc, History: svc,
		Errors:   errorGroups,
		Capacity: capacitySvc,
		Nodes:    svc, Machines: svc, Middleware: svc, Platform: platformHealth, Environment: environmentCheck,
		Services: svc, ServiceHours: hourStats,
		Incidents:         svc,
		IncidentsOverview: svc,
		Releases:          releasecompare.NewReleaseComparer(releasecompare.Deps{Snapshots: svc, Changes: svc, APM: agentQueries}),
		Plans:             planner,
		Probes:            probeSvc,
	}
	// 代码改动（错误详情、变更时间线）：读哪些仓库与 AI 的代码工具同一份范围（公开的 + 名单里的私有仓库）
	// 代码来源（设置 · 代码来源、服务详情、AI 的 code_source、代码改动同一份）：仓库能不能读与 AI 的代码工具同一份范围
	codeLocateDeps := codelocate.Deps{Snapshots: data.store, Registrations: data.db.CodeRegistrations, Images: imageMeta, History: data.db.CodeLocate, Errors: errorGroups}
	var ghScope *aitools.GitHubRepoScope
	if codeHost != nil {
		// GitHub 工具只读公开仓库 + 显式列入白名单的私有仓库
		ghScope = aitools.NewGitHubRepoScope(codeHost, cfg.AI.GitHubPrivateRepos)
		codeLocateDeps.Readability, codeLocateDeps.Visibility, codeLocateDeps.Code = ghScope, ghScope, codeHost
	}
	codeSources := codelocate.NewCodeLocator(codeLocateDeps)
	toolDeps.CodeSources, toolDeps.CodeLocator = codeSources, codeSources
	// 调查与复盘的上下文多「代码位置」一节（挂在事件上的错误由后端先对到代码）；交报告时按同一份代码托管核对代码位置
	aiopsEnricher.SetCodeLocations(codeSources, errorGroups, codeHost)
	q.ConformanceQuery.SetCodeSources(codeSources) // 接入体检的「代码来源」一项
	codeChanges := codechanges.NewCodeChangeService(codechanges.Deps{Sources: codeSources, Changes: svc, Snapshots: data.store})
	if codeHost != nil {
		codeChanges = codechanges.NewCodeChangeService(codechanges.Deps{GitHub: codeHost, Scope: ghScope, Sources: codeSources, Changes: svc, Snapshots: data.store})
		toolDeps.GitHub = codeHost
		toolDeps.GitHubScope = ghScope
	}
	aitools.Register(aiService.Tools(), toolDeps)
	// AI 工具底座：对话、深度分析、复盘起草、MCP 调工具的唯一门（权限、敏感上限、审计、下发者、留存都在那一处）
	toolBase, err := toolbase.NewToolBase(aiService.Tools(), data.db.Audit, toolbase.Options{ContentRetention: cfg.Database.AIToolResultRetention, TestTools: cfg.TestTools.List()})
	if err != nil {
		return nil, fmt.Errorf("初始化 AI 工具底座: %w", err)
	}
	aiService.SetToolBase(toolBase)
	aiopsEnricher.SetTools(toolBase) // 初步看法的材料：退出过的容器最后的日志
	// 回答旁「引用的数据」与「你还可以」：快照里的现值与曲线、事件状态、有没有等批准的方案
	aiService.SetRefResolver(aitools.NewRefResolver(data.store, aiopsEngine, planner, podMetrics))
	aiService.SetErrorGroupNames(errorGroups) // 步骤里按指纹查错误时写这种错误的名字
	log.Info("AI 工具注册完成", "tools", aiService.Tools().Names())

	// 11.2 MCP 入口（可选），与网页同一个端口
	var mcpEntry gateway.MCPEntry
	if access.programs.Enabled() {
		if mcpEntry, err = newMCPServer(cfg, svc, data.db, access.programs, aiService.Tools(), toolBase); err != nil {
			return nil, err
		}
	}

	// 12. 初始化 Gateway
	// 12.1 外部登录（可选）
	externalLogin, err := newExternalLogin(cfg, data.db, svc, userOps.SignOutEverywhere, access.sessions)
	if err != nil {
		return nil, err
	}

	// 事件处理流程（A3）：转交对象要有处理事件的权限（取自网关的权限表）；认领、转交、放手各发一条说明
	incidentFlow := incidentflow.NewIncidentFlow(data.db.IncidentOwners, data.db.AIOpsIncident, data.db.User, func(role int) bool {
		return middleware.Allowed(role, middleware.PermIncidentManage)
	})
	incidentFlow.SubscribeActivity(alertMgr.OnIncidentActivity)

	if cfg.Server.ClientIPHeader == "" {
		log.Warn("未配置 MASTER_GATEWAY_CLIENT_IP_HEADER：审计记录的地址与按地址限流只能看到入口代理，所有客户端共用一个限流额度")
	}
	gw := gateway.NewServer(gateway.Config{
		MCP:                mcpEntry,
		Programs:           access.programs,
		Machines:           access.machines,
		Port:               cfg.Server.GatewayPort,
		Service:            svc,
		Sessions:           access.sessions,
		Database:           data.db,
		AIService:          aiService,
		AnalyzeTrigger:     aiopsEnricher,
		GitHubClient:       ghClient,
		ExternalLogin:      externalLogin,
		LocalAccounts:      access.localAccounts,
		NotifyTester:       alertMgr, // 接收人测试发送走网关（同一套权限与审计）
		Planner:            planner,
		Autonomy:           autonomy,
		WritingLanguage:    writingLanguage,
		Conditions:         conditions,
		Capacity:           capacitySvc,
		ErrorGroups:        errorGroups,
		CodeChanges:        codeChanges,
		CodeSources:        codeSources,
		CodeLocate:         codeSources,
		Profiles:           profileSvc,
		Detectors:          detectors,
		Probes:             probeSvc,
		PlatformHealth:     platformHealth,
		Environment:        environmentCheck,
		EntryPaths:         entryPaths,
		Postmortems:        postmortems,
		IncidentFlow:       incidentFlow,
		NewUsuals:          aiopsEngine,
		PodMetrics:         podMetrics,
		AgentQueries:       agentQueries,
		ConformanceRecheck: conformance.NewRechecker(cmdOps, nil).WithMemory(conformanceMemory).WithCodeSources(codeSources),
		AuditRetention:     cfg.Database.AuditRetention,

		ConversationRetention: cfg.Database.AIConversationRetention,
		OwnAITools:            ownAITools(cfg, aiService.Tools().Names(), access.programs.Enabled(), data.db.AIToolStats),
	})
	log.Info("Gateway 初始化完成", "port", cfg.Server.GatewayPort)

	return &Master{
		store:         data.store,
		bus:           data.bus,
		database:      data.db,
		recurJournal:  recurJournal,
		processor:     proc,
		service:       svc,
		agentSDK:      agentServer,
		gateway:       gw,
		externalLogin: externalLogin,
		localAccounts: access.localAccounts,
		programs:      access.programs,
		machines:      access.machines,
		selfProfile:   selfprofile.NewSelfProfileServer(cfg.Server.PprofPort),
		eventPersist:  eventPersist,
		alertManager:  alertMgr,
		aiopsEngine:   aiopsEngine,
		aiopsEnricher: aiopsEnricher,
		planner:       planner,
		profileHints:  profileHints,
		conditions:    conditions,
		postmortems:   postmortems,
		capacity:      capacitySvc,
		health:        health,
		errorGroups:   errorGroups,
		hourStats:     hourStats,
		releaseWatch:  releaseWatch,
		telemetry:     tel,

		serviceWorkloads: serviceWorkloads,
		imageMeta:        imageMeta,
		codeRefresher:    codeRefresher,

		lostResults: cmdOps,

		retentionJobs: append(hourStatsRetention(hourStats), []retentionJob{
			{name: "已结束（退出、作废、过期）的登录会话", keep: session.EndedRetention, purge: data.db.AuthSessions.DeleteEndedBefore},
			{name: "给成员寄的信寄成没有", keep: accountmail.Retention, purge: data.db.AccountMail.DeleteBefore},
			{name: "指令历史", keep: cfg.Database.CommandHistoryRetention, purge: cmdOps.PurgeHistoryBefore},
			{name: "审计记录", keep: cfg.Database.AuditRetention, purge: data.db.Audit.DeleteBefore},
			{name: "已恢复的 AIOps 事件", keep: cfg.Database.AIOpsIncidentRetention, purge: data.db.AIOpsIncident.DeleteResolvedBefore},
			// 挂在事件上的方案随事件删；不挂的（容量页、手动建的）按同一个保留期、从方案自己结束时算
			{name: "不挂在事件上的方案", keep: cfg.Database.AIOpsIncidentRetention, purge: planner.PurgeDetachedBefore},
			{name: "AI 分析报告", keep: cfg.Database.AIReportRetention, purge: data.db.AIReport.DeleteBefore},
			// AI 读到的内容档原文：到期只清内容、行保留（工具调用与结果要成对）
			{name: "AI 对话工具结果原文", keep: cfg.Database.AIToolResultRetention, purge: data.db.AIMessage.ClearToolContentBefore},
			{name: "AI 调查步骤摘要", keep: cfg.Database.AIToolResultRetention, purge: data.db.AIReport.ClearStepContentBefore},
			// 对话从最后一次提问算：还在用的对话不会因为建得早被删
			{name: "AI 对话", keep: cfg.Database.AIConversationRetention, purge: data.db.AIConversation.DeleteInactiveBefore},
			{name: "变更记录", keep: record.Keep, purge: data.db.ChangeEvents.DeleteBefore},
			{name: "剖析结果", keep: profiles.Retention, purge: data.db.Profile.DeleteBefore},
			{name: "工作负载的版本历史", keep: live.HistoryRetention, purge: data.db.CodeLocate.DeleteWorkloadRevisionsSeenBefore},
		}...),
	}, nil
}

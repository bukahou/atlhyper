// Package atlhyper_master_v2 Master V2 核心包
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
//	master, err := atlhyper_master_v2.NewMaster()
//	master.Run(ctx)
package atlhyper_master_v2

import (
	"AtlHyper/atlhyper_master_v2/actions"
	"AtlHyper/atlhyper_master_v2/agentquery"
	aitools "AtlHyper/atlhyper_master_v2/ai/tools"
	"AtlHyper/atlhyper_master_v2/alertcond"
	"AtlHyper/atlhyper_master_v2/capacity"
	"AtlHyper/atlhyper_master_v2/chainsource"
	"AtlHyper/atlhyper_master_v2/codechanges"
	"AtlHyper/atlhyper_master_v2/codehost"
	"AtlHyper/atlhyper_master_v2/codehost/githubhost"
	"AtlHyper/atlhyper_master_v2/codelocate"
	"AtlHyper/atlhyper_master_v2/codelocate/imagemeta"
	"AtlHyper/atlhyper_master_v2/codelocate/live"
	"AtlHyper/atlhyper_master_v2/errorgroups"
	"AtlHyper/atlhyper_master_v2/genai"
	"AtlHyper/atlhyper_master_v2/incidentflow"
	"context"
	"fmt"
	"os"
	"os/signal"
	"slices"
	"syscall"
	"time"

	"go.opentelemetry.io/otel"

	"AtlHyper/atlhyper_master_v2/agentsdk"
	"AtlHyper/atlhyper_master_v2/ai"
	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/ai/writinglang"
	"AtlHyper/atlhyper_master_v2/aiops"
	aiopscore "AtlHyper/atlhyper_master_v2/aiops/core"
	"AtlHyper/atlhyper_master_v2/aiops/enricher"
	aiopsincident "AtlHyper/atlhyper_master_v2/aiops/incident"
	"AtlHyper/atlhyper_master_v2/auth/apitoken"
	"AtlHyper/atlhyper_master_v2/auth/oidc"
	"AtlHyper/atlhyper_master_v2/auth/session"
	"AtlHyper/atlhyper_master_v2/changes"
	"AtlHyper/atlhyper_master_v2/codeframe"
	"AtlHyper/atlhyper_master_v2/config"
	"AtlHyper/atlhyper_master_v2/conformance"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/datahub"
	"AtlHyper/atlhyper_master_v2/entrypath"
	"AtlHyper/atlhyper_master_v2/gateway"
	"AtlHyper/atlhyper_master_v2/gateway/handler"
	"AtlHyper/atlhyper_master_v2/gateway/middleware"
	"AtlHyper/atlhyper_master_v2/github"
	"AtlHyper/atlhyper_master_v2/loggap"
	"AtlHyper/atlhyper_master_v2/mcpserver"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/mq"
	"AtlHyper/atlhyper_master_v2/notifier"
	"AtlHyper/atlhyper_master_v2/podmetrics"
	"AtlHyper/atlhyper_master_v2/postmortem"
	"AtlHyper/atlhyper_master_v2/probes"
	"AtlHyper/atlhyper_master_v2/processor"
	"AtlHyper/atlhyper_master_v2/profiles"
	"AtlHyper/atlhyper_master_v2/releasecompare"
	"AtlHyper/atlhyper_master_v2/runtimeview"
	"AtlHyper/atlhyper_master_v2/selfprofile"
	"AtlHyper/atlhyper_master_v2/service"
	"AtlHyper/atlhyper_master_v2/service/operations"
	"AtlHyper/atlhyper_master_v2/service/query"
	"AtlHyper/atlhyper_master_v2/service/sync"
	"AtlHyper/atlhyper_master_v2/serviceworkload"
	"AtlHyper/atlhyper_master_v2/slo"
	"AtlHyper/atlhyper_master_v2/telemetry"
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
	mcpEntry     *mcpserver.Server   // MCP 入口；MASTER_MCP_PORT 为 0 时不启用，为 nil
	selfProfile  *selfprofile.Server // 自己的剖析端口；MASTER_PPROF_PORT 为 0 时不开
	eventPersist *sync.EventPersistService
	alertManager notifier.AlertManager
	// AIOps 引擎与它的分析（事件变化触发的后台分析）
	aiopsEngine   aiops.Engine
	aiopsEnricher *enricher.Enricher
	// 只增不减的数据定期按保留期清理
	retentionJobs []retentionJob
	lostResults   *operations.CommandService // 把执行结果没记下来的指令在历史里记为结果未知（启动时与之后每分钟）
	planner       *actions.PlanService
	profileHints  *actions.ProfileSuggester // 服务慢而 CPU 不高时建议抓一次协程剖析
	conditions    *alertcond.Service
	postmortems   *postmortem.Service
	capacity      *capacity.Service
	errorGroups   *errorgroups.Service
	telemetry     *telemetry.Provider

	// 链路服务名与 Deployment 的对应（Master 记下并存库），快照进 DataHub 之前补进去
	serviceWorkloads serviceworkload.Memory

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
		return nil, fmt.Errorf("Agent 入口配置无效: %w", err)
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

	// 1. 初始化 Store (数据存储)
	store := datahub.NewStore(datahub.Config{
		EventRetention:    cfg.DataHub.EventRetention,
		HeartbeatExpire:   cfg.DataHub.HeartbeatExpire,
		SnapshotRetention: cfg.DataHub.SnapshotRetention,
	})
	log.Info("Store 初始化完成")

	// 2. 初始化 CommandBus (消息队列)
	bus := mq.NewCommandBus()
	log.Info("CommandBus 初始化完成")

	// 3. 初始化 Database（打开、迁移、核对凭据加密密钥、重新加密）
	db, dbPath, err := openMainDatabase(cfg)
	if err != nil {
		return nil, err
	}

	// 3.1 种子 AI Provider（从环境变量自动创建，仅首次无数据时生效）
	if err := database.SeedAIProvider(context.Background(), db, &cfg.AI.Seed); err != nil {
		log.Warn("AI Provider 种子初始化失败", "err", err)
	}

	// 4. 初始化 EventPersistService
	eventPersist := sync.NewEventPersistService(
		store,
		db.Event,
		sync.EventPersistConfig{
			RetentionDays:   cfg.Event.RetentionDays,
			MaxCount:        cfg.Event.MaxCount,
			CleanupInterval: cfg.Event.CleanupInterval,
			TestTools:       cfg.TestTools.List(),
		},
	)
	log.Info("事件持久化服务初始化完成")

	// 4.1 初始化 SLO 路由映射更新器（仅保留路由映射写入，时序数据已迁移至 OTelSnapshot + ClickHouse）
	sloRouteUpdater := slo.NewRouteUpdater(db.SLO)
	log.Info("SLO 路由映射更新器初始化完成")

	// 4.2 自带检测的开关（和平时比、容器出问题、Agent 失联）
	detectors, err := newDetectorSwitches(context.Background(), db.NotifyDetector, cfg.DataHub.HeartbeatExpire)
	if err != nil {
		return nil, err
	}

	// 4.3 变更记录：比对前后两份快照（发布、扩缩容、改配置、任务、封锁节点、节点重启）；AIOps 引擎读它比出来的节点重启
	changeRecorder := changes.NewChangeRecorder(store, db.ChangeEvents).WithCommands(db.Command).WithNodeBoots(db.NodeBoots)

	// 4.4 初始化 AIOps 引擎（复发先记进主库旁边的复发日志，停机时没写进主库的下次启动补写）
	recurJournal, err := openRecurrenceJournal(dbPath)
	if err != nil {
		return nil, fmt.Errorf("failed to open recurrence journal: %w", err)
	}
	var aiopsEngine aiops.Engine
	aiopsEngine = aiopscore.NewEngine(aiopscore.EngineConfig{
		RecurrenceJournal: recurJournal,
		Meter:             otel.Meter(aiopsincident.MeterName),
		Detectors:         detectors,
		Store:             store,
		GraphRepo:         db.AIOpsGraph,
		BaselineRepo:      db.AIOpsBaseline,
		IncidentRepo:      db.AIOpsIncident,
		SLORepo:           db.SLO,
		// 总览「风险分」的曲线
		RiskHistoryRepo: db.AIOpsRiskHistory,
		// 节点不就绪或重启当根因：重启由变更记录器按开机编号比出来
		NodeReboots: changeRecorder,
		Releases:    changeRecorder,
		// 计划内的中断：维护时段里、策略只能停旧起新的发布期间断掉的，不当故障报
		Expected: interruptionSources(db, store, changeRecorder),
		// 事件成员的 K8s 事件：测试工具名单前缀的来源不记（与 K8s 事件落库同一份名单）
		TestTools: cfg.TestTools.List(),
	})
	log.Info("AIOps 引擎初始化完成")

	// 4.5 链路服务名与 Deployment 的对应：Deployment 还在就一直记着（Agent 只带最近 7 天的），快照写入之前补进去
	serviceWorkloads := serviceworkload.NewServiceWorkloadMemory(db.TracedServiceWorkloads)
	conformanceMemory := conformance.NewReportMemory().WithStore(db.ConformanceReport)
	if err := conformanceMemory.Restore(context.Background()); err != nil {
		log.Warn("接入体检的上一次结果没读回来，等 Agent 下一次带", "err", err)
	}
	logGaps := loggap.NewGapMemory() // 日志平时最长的空档（日志新鲜度判断流用），只在内存里

	// 4.6 代码来源：按镜像摘要读 OCI 标注（公开镜像匿名读，结果按摘要存库）、每个工作负载跑过哪些摘要；后台每分钟一轮，只读快照
	imageMeta := imagemeta.NewImageMetaCache(imagemeta.NewOCIReader(imageMetaRequestTimeout), db.CodeLocate, imagemeta.DefaultLimits)
	codeHistory := live.NewWorkloadHistory(db.CodeLocate)
	codeRefresher := codelocate.NewCodeSourceRefresher(store, store, imageMeta, codeHistory)

	// 5. 初始化 Processor（写入路径）：收下快照就回 Agent，下面几步在后台按集群一份一份做
	proc := processor.NewProcessor(processor.Config{
		Store: store,
		// 链路服务名对应、接入体检的完整结果（只带摘要的那几份补成记下的）
		Enricher: processor.ChainEnrichers(serviceWorkloads, conformanceMemory, logGaps),
		OnSnapshotReceived: func(clusterID string) {
			// 同步事件到数据库
			if err := eventPersist.Sync(clusterID); err != nil {
				log.Error("事件同步失败", "cluster", clusterID, "err", err)
			}
			// 更新 SLO 路由映射（时序数据已迁移，仅保留路由映射更新）
			if err := sloRouteUpdater.Sync(store, clusterID); err != nil {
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
	cmdOps := operations.NewCommandService(bus, db.Command, storePresence{store: store})
	adminOps := operations.NewAdminService(db.AIProvider, db.AIRoleBudget)
	log.Info("操作服务初始化完成")

	// 6.1 外部探测：配置存这里（Agent 拉），结果经指令通道查 Agent
	probeSvc := probes.NewProbeService(db.ProbeTarget, db.SLO, cmdOps, store)
	aiopsEngine.SetProbeFailures(probeSvc) // 被连带对象的域名一层：读自带检测已经读到的探测结果，不另查
	// 6.2 入口路径：声明的共用组件存库，网关那一段每次从快照推（集群设置、故障链的变更关联、调查的上下文共用）
	entryPaths := entrypath.NewEntryPathService(db.EntryComponents, store, db.Cluster)

	// 6.3 Pod 的资源曲线（C2）：经 Agent 取 kubelet 统计；服务详情、故障链的 Pod 一环、回答里的 Pod 卡片共用
	agentQueries := agentquery.NewAgentQueryRunner(cmdOps)
	probeSvc.ShareQueries(agentQueries)
	podMetrics := podmetrics.NewPodMetricsService(agentQueries, store)

	// 7. 初始化 AI Service（Enricher 依赖 AIService）
	aiService := ai.NewService(
		ai.ServiceConfig{BedrockRegion: cfg.AI.BedrockRegion},
		db.AIProvider, db.AIModel, db.AIRoleBudget,
		db.AIConversation, db.AIMessage,
	)
	log.Info("AI 服务初始化完成 (动态配置)")

	// 7.1 初始化 AIOps Enricher（通过 ai.AIService 接口调用 LLM，不再直接操作 ai/llm）
	aiopsEnricher := enricher.NewEnricher(db.AIOpsIncident, db.AIReport, aiService)
	aiopsEnricher.SetStore(store)              // OTel 上下文丰富：读取 OTelSnapshot
	aiopsEnricher.SetPodMetrics(podMetrics)    // 事件 Pod 的内存曲线进调查上下文（没采到时写明）
	aiopsEnricher.SetNodeHistory(agentQueries) // 调查上下文的节点走势：快照盖不住起点前 2 小时时经 Agent 查节点历史
	aiopsEnricher.SetEventSource(db.Event)     // 持久化 K8s event 进入分析上下文
	aiopsEnricher.SetTestTools(cfg.TestTools.List())
	// 深度分析报告只有拥有 ai.analyze 的人能看：工具按这一级的权限授权，不多给
	analysisAudience := middleware.MinLevelFor(middleware.PermAIAnalyze)
	aiopsEnricher.SetAnalysisToolPolicy(analysisAudience, func(p string) bool {
		return middleware.Allowed(analysisAudience, middleware.Permission(p))
	})
	aiopsEnricher.SetMaxAutoInvestigations(cfg.AI.MaxAutoInvestigations)
	aiopsEnricher.EnableBackgroundTrigger(db.AIRoleBudget, opsLocation)
	aiopsEnricher.SetTimeZone(opsLocation) // 调查与复盘正文里的时间按运维时区写（与页面、通知一致）
	// 后台调查、复盘起草、后台摘要用哪种语言写（设置 · AI；对话跟提问人的界面语言）
	writingLanguage := writinglang.NewWritingLanguageSettings(db.Settings)
	aiopsEnricher.SetWritingLanguage(writingLanguage)
	// 7.2 方案（A1）：分析报告里带类型化改动的建议建成待批准方案；批准后由 Master 下发、观察、没达标改回去。
	// 建不建方案、哪些不等批准由档位（A2）决定；「限制」卡片的几项从各自的出处取
	autonomy := actions.NewAutonomyService(db.AIAutonomy, db.AIRoleBudget, model.AutonomyLimits{
		MaxRounds: ai.DefaultAnalyzeMaxRounds, MaxToolsPerRound: ai.MaxToolCallsPerRound, ToolTimeoutSeconds: int(cfg.AI.ToolTimeout / time.Second),
		ChatMinLevel: middleware.MinLevelFor(middleware.PermAIChat), MaxAutoInvestigations: cfg.AI.MaxAutoInvestigations,
	})
	aiopsEnricher.SetAutoModelGate(autonomy) // 0 档（只看）：自动摘要、自动调查都不调模型
	agentEvidence := chainsource.NewAgentEvidenceReader(agentQueries)
	planner := actions.NewPlanService(db.ActionPlans, cmdOps, store, db.AIOpsIncident, autonomy, db.Audit)
	// 成功条件按事件里出过的信号推（基线定平时上沿），期满时经 Agent 现查服务指标
	planner.SetCriteriaSources(actions.CriteriaSources{Signals: db.AIOpsIncident, Baselines: aiopsEngine, Services: agentEvidence})
	planner.SetIncidentTimeline(db.AIOpsIncident) // 批准、执行完成与结果记进事件时间线
	planner.SetCommandRecords(db.Command)         // 结果没回来的重启期满时、主控重启后接手时按指令号核对指令历史
	// 调查给的方案按改动的对象挂到它自己的事件；新结论按报告认这起事件的调查更早给的方案
	planner.SetIncidentRouting(actions.IncidentRouting{Entities: db.AIOpsIncident, Reports: db.AIReport})
	aiopsEnricher.SetPlanSink(planner)
	aiopsEnricher.SetPlanSource(planner)          // 事件里的方案（谁批准、改了什么、结果）进调查与复盘起草的上下文
	aiopsEnricher.SetCoGroups(aiopsEngine)        // 同一时刻同一条检测开的几起归成一组：只自动调查代表那一起
	aiopsEnricher.SetLinks(aiopsEngine)           // 拓扑归并的源头与受影响事件写进调查与复盘的上下文
	aiopsEnricher.SetIncidentDetails(aiopsEngine) // 自动深度分析先等一小段，到点按事件详情判断很快自己恢复
	aiopsEngine.SubscribeTransitions(aiopsEnricher.OnIncidentTransition)
	aiopsEngine.SubscribeCoGroups(aiopsEnricher.OnCoGroupMember) // 代表有结论后又有组员加入：自动重查一次
	// 7.3 告警条件（A5）：用户定的线，过线并持续够久就经引擎开立事件（与系统发现的事件走同一条路）
	conditions := alertcond.NewConditionService(db.AlertConditions, aiopsEngine, store)
	aiopsEngine.SetConditionClearing(conditions)           // 条件与自带检测开的事件「已回落、确认中」与状态机的同一个判断（事件页、通知、自动调查）
	conditions.SetHistory(cmdOps, conditionHistoryTimeout) // 回放「过去 7 天会触发几次」经 Agent 查历史
	conditions.SetProbes(probeSvc)                         // 探测条件：各域名的最新状态与回放用的分桶结果
	conditions.SetExpected(aiopsEngine)                    // 要开事件时，先问是不是计划内的中断
	conditions.SetDetectors(detectors, store)              // 自带检测「从外面打不开」「证书快到期」：按路由里的域名各一条隐含的条件，开事件
	// 7.3.1 容量（S6）：几小时算一次多久用完、申请的和实际用的；「生成方案」交给方案服务
	capacitySvc := capacity.NewCapacityService(db.CapacityResult, cmdOps, store, store, planner, capacity.Config{Params: model.DefaultCapacityParams()})
	// 7.3.2 错误合并（S4）：每分钟经 Agent 查一次刚过去那一段的分组计数，记下每一种与每一回
	errorGroups := errorgroups.NewErrorGroupService(db.ErrorGroups, cmdOps, store, aiopsEngine, store)
	errorGroups.ShareQueries(agentQueries)
	conditions.SetErrors(errorGroups)      // 错误条件：每分钟刷新的次数留在内存里按时间段数，回放按 5 分钟一格取历史
	conditions.SetErrorBriefs(errorGroups) // 错误条件盯的是哪一种（服务、类型、操作）：事件详情与调查的上下文写出来
	errorGroups.SetWatchers(conditions)    // 错误分组反查盯着它的条件开的事件
	aiopsEnricher.SetConditionTargets(conditions)
	aiopsEnricher.SetProbeTargets(probeSvc) // 自带检测开的事件：检测目标的路径、期望与门槛进调查的上下文
	aiopsEnricher.SetEntryPaths(entryPaths) // 入口事件：从外面到入口经过的组件（自动推的与声明的）进调查的上下文

	// 7.3.3 按需剖析（S3）：帧的归属与错误合并的堆栈同一份规则（codeframe）
	profileSvc := profiles.NewProfileService(db.Profile, cmdOps, store, profiles.Classifier{
		ClassOf: func(function, file string) string { return string(codeframe.ClassOf(function, file)) },
		IsWait:  codeframe.IsWaitFunction,
	})
	planner.SetProfiles(profileSvc) // 抓剖析的方案批准后经它抓，结果按 plan:<编号> 挂回方案
	// 事件升级、复发时判「服务慢而 CPU 不高」，满足就建议抓一次协程剖析（建方案；回调只入队）
	profileHints := actions.NewProfileSuggester(planner, actions.ProfileSuggestDeps{Policy: autonomy, Signals: db.AIOpsIncident,
		Snapshots: store, Targets: profileSvc, Baselines: aiopsEngine})
	aiopsEngine.SubscribeTransitions(profileHints.OnTransition)
	// 7.4 复盘（A4）：升级过的事件恢复时补记录，按档位用分析模型自动起草
	postmortems := postmortem.NewPostmortemService(postmortem.Deps{Repo: db.Postmortems, Incidents: aiopsEngine, Deliveries: db.NotifyDelivery,
		Users: db.User, Drafter: aiopsEnricher, Level: autonomy, Reports: db.AIReport, TestTools: cfg.TestTools.List()})
	aiopsEngine.SubscribeTransitions(postmortems.OnIncidentTransition)
	log.Info("AIOps Enricher 初始化完成（后台自动分析已启用）")

	// 8. 初始化 Query（读取路径）— 全部依赖通过构造函数注入
	q := query.NewQueryService(query.QueryServiceDeps{
		LogGaps:         logGaps,
		AIToolView:      toolbase.ViewPolicy{ContentRetention: cfg.Database.AIToolResultRetention},
		About:           query.AboutDeps{SchemaVersion: db.SchemaVersion, StartedAt: startedAt},
		ChangeEventRepo: db.ChangeEvents,
		ActionPlanRepo:  db.ActionPlans,

		// 故障链证据在快照之外的几样数：探测、经 Agent 的接口与语句统计和日志、剖析、容量
		Evidence: query.EvidenceSources{ProbeHosts: probeSvc, Agent: agentEvidence, Errors: errorGroups,
			Profiles: profileSvc, Rightsizing: capacitySvc, PlanProfiles: profileSvc},

		IncidentOwnerRepo:  db.IncidentOwners,
		AlertConditionRepo: db.AlertConditions,
		ConditionTargets:   conditions,
		PostmortemRepo:     db.Postmortems,
		DeliveryRepo:       db.NotifyDelivery,
		PodSeries:          podMetrics,
		ProbeSeries:        probeSvc,
		EntryPaths:         entryPaths,
		History:            agentEvidence,
		ProbeStatus:        probeSvc,
		RuntimeSeries:      runtimeview.NewRuntimeReader(agentQueries),
		ErrorGroups:        errorGroups,
		ErrorGroupNames:    errorGroups,
		Store:              store,
		Bus:                bus,
		EventRepo:          db.Event,
		SLORepo:            db.SLO,
		AIOpsEngine:        aiopsEngine,
		AIOpsAI:            aiopsEnricher,
		AdminRepos: query.AdminRepos{
			Audit:      db.Audit,
			Command:    db.Command,
			AIProvider: db.AIProvider,
			AIModel:    db.AIModel,
			AIBudget:   db.AIRoleBudget,
			AIReport:   db.AIReport,
		},
		GitHubRepos: query.GitHubRepos{
			GitHubInstall: db.GitHubInstall,
			RepoConfig:    db.RepoConfig,
		},
		UserRepo:     db.User,
		IdentityRepo: db.UserIdentity,

		ClusterRepo:       db.Cluster,
		ClusterAuthStatus: agentAuthStatus,
		ClusterProtocol:   agentProtocolStatus,

		NotifyRepos: query.NotifyRepos{
			Policy: db.NotifyPolicy, Alerts: db.NotifyAlert, Deliveries: db.NotifyDelivery,
			Receivers: db.NotifyReceiver, Rules: db.NotifyRule, Silences: db.NotifySilence,
			SMTP: db.NotifySMTP, Windows: db.MaintenanceWindows,
		},

		ServiceAccountRepo: db.ServiceAccount,
		APITokenRepo:       db.APIToken,
	})
	errorGroups.SetIncidentProgress(q) // 错误详情里挂着的那起事件查到哪一步
	aiopsEnricher.SetChanges(q)        // 上一份调查结论之后有没有新的变更：没有新证据时自动深度分析沿用它
	log.Info("查询层初始化完成")

	// 初始化 SLO 写入服务
	sloOps := operations.NewSLOService(db.SLO)

	// 初始化 GitHub 集成写入服务
	githubOps := operations.NewGitHubService(db.GitHubInstall)

	// 网页登录的会话：短期访问令牌 + 可轮换的刷新令牌（会话记在库里，退出、停用即时作废）
	sessions := session.NewSessionManager(session.Config{
		Secret: cfg.JWT.SecretKey, AccessTTL: cfg.Session.AccessTTL,
		IdleTimeout: cfg.Session.IdleTimeout, MaxLifetime: cfg.Session.MaxLifetime,
	}, db.AuthSessions)
	log.Info("登录会话初始化完成", "accessTTL", cfg.Session.AccessTTL.String(),
		"idleTimeout", cfg.Session.IdleTimeout.String(), "maxLifetime", cfg.Session.MaxLifetime.String())

	// 初始化用户写入服务（停用账号时作废其全部登录）
	userOps := operations.NewUserService(db.User, db.UserIdentity, sessions)

	// 初始化集群注册表写入服务（登记、签发 Agent 令牌）
	clusterRegistryOps := operations.NewClusterRegistryService(db.Cluster)

	// 初始化通知设置写入服务（策略、接收人、发件设置、路由规则、静默）
	notifyOps := operations.NewNotifyService(operations.NotifyRepos{
		Policy: db.NotifyPolicy, Receivers: db.NotifyReceiver, Rules: db.NotifyRule, Silences: db.NotifySilence,
		SMTP: db.NotifySMTP, Windows: db.MaintenanceWindows,
	})

	// 初始化服务账号写入服务（新建、修改、删除账号，签发与吊销访问令牌）
	serviceAccountOps := operations.NewServiceAccountService(db.ServiceAccount, db.APIToken)

	// 组合统一 Service
	svc := service.NewService(q, cmdOps, adminOps, sloOps, githubOps, userOps, clusterRegistryOps, notifyOps, serviceAccountOps)

	// 发布那一刻记下工作负载背后各服务平时的范围（发布前后的对比之后一直拿它判变没变坏）；快照回调在 Run 之后才开始
	changeRecorder.WithReleaseBaselines(releasecompare.NewReleaseBaselines(svc, svc))

	// 9. 初始化 AgentSDK
	agentServer := agentsdk.NewServer(agentsdk.Config{
		Port:           cfg.Server.AgentSDKPort,
		CommandTimeout: cfg.Timeout.CommandPoll,
		Bus:            bus,
		Parallel:       agentsdk.ParallelReads{Ops: cfg.AgentReads.PageQueries, AI: cfg.AgentReads.AIQueries},
		Processor:      proc,
		CmdRepo:        db.Command,
		Gate:           planner,                 // 方案的指令交给 Agent 之前再核对一次：事件恢复了、自动执行关了的撤掉
		NoteReceipt:    actions.NoteLateReceipt, // 方案已有结论之后才到的回执补记进方案与事件时间线

		AuthMode:         agentEntry.authMode,
		Clusters:         db.Cluster,
		AuthStatus:       agentAuthStatus,
		MaxSnapshotBytes: agentEntry.maxSnapshotBytes,
		ProbeTargets:     probeSvc,
		ProtocolStatus:   agentProtocolStatus,
	})
	log.Info("AgentSDK 初始化完成",
		"port", cfg.Server.AgentSDKPort,
		"authMode", agentEntry.authMode,
		"maxSnapshotMB", cfg.AgentSDK.MaxSnapshotMB)

	// 10. 初始化通知模块：告警来源（事件变化、Agent 心跳、K8s 事件）→ 管道 → 发送
	alertMgr, err := notifier.NewAlertManager(notifier.Config{
		Repos:                  notifyPipelineRepos(db, aiopsEngine),
		SMTP:                   db.NotifySMTP,
		Events:                 db.Event,
		Agents:                 store,
		PublicURL:              cfg.Server.PublicURL,
		Location:               opsLocation,
		HeartbeatCheckInterval: cfg.DataHub.HeartbeatExpire / 2,
		HeartbeatOfflineAfter:  cfg.DataHub.HeartbeatExpire,
		HeartbeatEnabled:       func() bool { return detectors.Enabled(model.DetectorAgentOffline) },
		K8sEventCheckInterval:  cfg.EventAlert.CheckInterval,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to init alert manager: %w", err)
	}
	// 事件变化交给通知模块。回调只入队：引擎拿着事件写入队列的锁时调用它
	aiopsEnricher.SetNotifyPolicy(alertMgr) // 起草复盘时这起事件适用的通知策略（从通知的实际配置渲染）
	aiopsEngine.SubscribeTransitions(alertMgr.OnIncidentTransition)
	aiopsEngine.SubscribeLinks(alertMgr.OnIncidentLink)
	aiopsEngine.SubscribeImpacts(alertMgr.OnIncidentImpacts) // 被连带的对象写进源头那条的影响范围
	aiopsEngine.SubscribeCoGroups(alertMgr.OnIncidentCoGroup)
	// 方案有了结果、3 档自己执行时发一条说明（跟着事件告警的路由）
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
			CallbackURL:    cfg.GitHub.CallbackURL,
		})
		if err != nil {
			log.Warn("GitHub Client 初始化失败，GitHub 集成不可用", "err", err)
		} else {
			// 从数据库恢复 Installation ID
			inst, _ := db.GitHubInstall.Get(context.Background())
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

	// 11.1 注册 AI 工具（定义都在 ai/tools；可选依赖缺失的工具不注册，清单里也就没有它）
	toolDeps := aitools.Deps{
		EntryPaths:  entryPaths,
		Clusters:    svc,
		Overview:    svc,
		Commands:    cmdOps,
		ToolTimeout: cfg.AI.ToolTimeout,
		AIOps:       aiopsEngine,
		SummarizeIncident: func(ctx context.Context, incidentID string) (any, error) {
			return aiopsEnricher.Summarize(ctx, incidentID)
		},
		Snapshots: store,
		Events:    db.Event,
		Changes:   svc,
		Chains:    svc,
		Pods:      podMetrics,
		SLORoutes: svc,
		// describe ConfigMap：与页面 ConfigMap 详情同一个查询
		ConfigMaps: svc,
		// 页面已有结论的同一个出处
		SLOView:   svc,
		Errors:    errorGroups,
		Capacity:  capacitySvc,
		Nodes:     svc,
		Services:  svc,
		Incidents: svc,
		// 事件页顶部的汇总：与页面同一个算法
		IncidentsOverview: svc,
		Plans:             planner,
		Probes:            probeSvc,
	}
	// 代码改动（错误详情、变更时间线）：读哪些仓库与 AI 的代码工具同一份范围（公开的 + 名单里的私有仓库）
	// 代码来源（设置 · 代码来源、服务详情、AI 的 code_source、代码改动同一份）：仓库能不能读与 AI 的代码工具同一份范围
	codeLocateDeps := codelocate.Deps{Snapshots: store, Registrations: db.CodeRegistrations, Images: imageMeta, History: db.CodeLocate, Errors: errorGroups}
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
	codeChanges := codechanges.NewCodeChangeService(codechanges.Deps{Sources: codeSources, Changes: svc, Snapshots: store})
	if codeHost != nil {
		codeChanges = codechanges.NewCodeChangeService(codechanges.Deps{GitHub: codeHost, Scope: ghScope, Sources: codeSources, Changes: svc, Snapshots: store})
		toolDeps.GitHub = codeHost
		toolDeps.GitHubScope = ghScope
	}
	aitools.Register(aiService.Tools(), toolDeps)
	// AI 工具底座：对话、深度分析、复盘起草、MCP 调工具的唯一门（权限、敏感上限、审计、下发者、留存都在那一处）
	toolBase, err := toolbase.NewToolBase(aiService.Tools(), db.Audit, toolbase.Options{ContentRetention: cfg.Database.AIToolResultRetention, TestTools: cfg.TestTools.List()})
	if err != nil {
		return nil, fmt.Errorf("初始化 AI 工具底座: %w", err)
	}
	aiService.SetToolBase(toolBase)
	// 回答旁「引用的数据」与「你还可以」：快照里的现值与曲线、事件状态、有没有等批准的方案
	aiService.SetRefResolver(aitools.NewRefResolver(store, aiopsEngine, planner, podMetrics))
	aiService.SetErrorGroupNames(errorGroups) // 步骤里按指纹查错误时写这种错误的名字
	log.Info("AI 工具注册完成", "tools", aiService.Tools().Names())

	// 11.2 MCP 入口（可选）：外部 AI 客户端凭服务账号的访问令牌，或（配了 OAuth 时）凭成员本人授权、
	// 外部授权服务器签给本入口的访问令牌，调用开放名单里的只读工具
	var mcpEntry *mcpserver.Server
	if cfg.MCP.Port > 0 {
		var mcpOAuth *mcpserver.OAuthConfig
		if cfg.MCP.OAuth.Enabled() {
			if mcpOAuth, err = newMCPOAuth(cfg, svc); err != nil {
				return nil, fmt.Errorf("初始化 MCP 入口: %w", err)
			}
		}
		mcpEntry, err = mcpserver.NewServer(mcpserver.Config{
			Port:          cfg.MCP.Port,
			Tools:         aiService.Tools(),
			Base:          toolBase,
			Authenticator: apitoken.NewAuthenticator(svc, svc, time.Now),
			OAuth:         mcpOAuth,
			Clusters:      svc,
			Audit:         db.Audit,
			Allowed: func(level int, permission string) bool {
				return middleware.Allowed(level, middleware.Permission(permission))
			},
			// 每个等级一份工具清单：服务账号最高到 Operator，成员可以是任何一级
			Levels:             middleware.RoleLevels(),
			RateLimitPerMinute: cfg.MCP.RateLimitPerMinute,
			MaxResultRunes:     cfg.MCP.MaxResultChars,
			// 比工具自己的执行超时多留一些，让工具先报出自己的超时
			CallTimeout: cfg.AI.ToolTimeout + 15*time.Second,
		})
		if err != nil {
			return nil, fmt.Errorf("初始化 MCP 入口: %w", err)
		}
		log.Info("MCP 入口初始化完成", "port", cfg.MCP.Port, "oauth", mcpOAuth != nil)
	}

	// 12. 初始化 Gateway
	// 12.1 外部身份登录（OIDC，可选）：首登自动建为成员（0 级），由管理员提升
	var oidcModule *oidc.Module
	if cfg.OIDC.Enabled() {
		oidcModule = oidc.NewModule(oidc.Config{
			Issuer:         cfg.OIDC.Issuer,
			ClientID:       cfg.OIDC.ClientID,
			ClientSecret:   cfg.OIDC.ClientSecret,
			RedirectURL:    cfg.OIDC.RedirectURL,
			CookieSecret:   cfg.OIDC.CookieSecret,
			CookieSecure:   cfg.OIDC.CookieSecure,
			DisplayName:    cfg.OIDC.DisplayName,
			ClientIPHeader: cfg.Server.ClientIPHeader,
			NewUserRole:    middleware.RoleMember,
			Accounts:       svc,
			StartSession:   handler.StartSessionCookie(sessions, time.Now),
			// 回调请求的主体是访客、一律 302：登录成功的人与结果由这里交给审计
			OnLogin: func(ctx context.Context, userID int64, username string, role int) {
				middleware.RecordAuditSubject(ctx, userID, username, role)
				middleware.RecordAuditOutcome(ctx, true)
			},
		})
		log.Info("OIDC 登录已启用（首次使用时连接 issuer）", "issuer", cfg.OIDC.Issuer)
	}

	// 事件处理流程（A3）：转交对象要有处理事件的权限（取自网关的权限表）；认领、转交、放手各发一条说明
	incidentFlow := incidentflow.NewIncidentFlow(db.IncidentOwners, db.AIOpsIncident, db.User, func(role int) bool {
		return middleware.Allowed(role, middleware.PermIncidentManage)
	})
	incidentFlow.SubscribeActivity(alertMgr.OnIncidentActivity)

	if cfg.Server.ClientIPHeader == "" {
		log.Warn("未配置 MASTER_GATEWAY_CLIENT_IP_HEADER：审计记录的地址与按地址限流只能看到入口代理，所有客户端共用一个限流额度")
	}
	// 配了 MCP 入口时健康检查要它在监听（不把 nil 指针装进接口）
	var mcpState gateway.ListenerState
	if mcpEntry != nil {
		mcpState = mcpEntry
	}
	gw := gateway.NewServer(gateway.Config{
		MCPEntry:           mcpState,
		Port:               cfg.Server.GatewayPort,
		Service:            svc,
		Sessions:           sessions,
		Database:           db,
		AIService:          aiService,
		AnalyzeTrigger:     aiopsEnricher,
		GitHubClient:       ghClient,
		OIDC:               oidcModule,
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
		EntryPaths:         entryPaths,
		Postmortems:        postmortems,
		IncidentFlow:       incidentFlow,
		PodMetrics:         podMetrics,
		AgentQueries:       agentQueries,
		ConformanceRecheck: conformance.NewRechecker(cmdOps, nil).WithMemory(conformanceMemory).WithCodeSources(codeSources),
		AuditRetention:     cfg.Database.AuditRetention,

		ConversationRetention: cfg.Database.AIConversationRetention,
		OwnAITools:            ownAITools(cfg, aiService.Tools().Names(), mcpEntry != nil, db.AIToolStats),
	})
	log.Info("Gateway 初始化完成", "port", cfg.Server.GatewayPort)

	return &Master{
		store:         store,
		bus:           bus,
		database:      db,
		recurJournal:  recurJournal,
		processor:     proc,
		service:       svc,
		agentSDK:      agentServer,
		gateway:       gw,
		mcpEntry:      mcpEntry,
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
		errorGroups:   errorGroups,
		telemetry:     tel,

		serviceWorkloads: serviceWorkloads,
		imageMeta:        imageMeta,
		codeRefresher:    codeRefresher,

		lostResults: cmdOps,

		retentionJobs: []retentionJob{
			{name: "指令历史", keep: cfg.Database.CommandHistoryRetention, purge: cmdOps.PurgeHistoryBefore},
			{name: "审计记录", keep: cfg.Database.AuditRetention, purge: db.Audit.DeleteBefore},
			{name: "已恢复的 AIOps 事件", keep: cfg.Database.AIOpsIncidentRetention, purge: db.AIOpsIncident.DeleteResolvedBefore},
			// 挂在事件上的方案随事件删；不挂的（容量页、手动建的）按同一个保留期、从方案自己结束时算
			{name: "不挂在事件上的方案", keep: cfg.Database.AIOpsIncidentRetention, purge: planner.PurgeDetachedBefore},
			{name: "AI 分析报告", keep: cfg.Database.AIReportRetention, purge: db.AIReport.DeleteBefore},
			// AI 读到的内容档原文：到期只清内容、行保留（工具调用与结果要成对）
			{name: "AI 对话工具结果原文", keep: cfg.Database.AIToolResultRetention, purge: db.AIMessage.ClearToolContentBefore},
			{name: "AI 调查步骤摘要", keep: cfg.Database.AIToolResultRetention, purge: db.AIReport.ClearStepContentBefore},
			// 对话从最后一次提问算：还在用的对话不会因为建得早被删
			{name: "AI 对话", keep: cfg.Database.AIConversationRetention, purge: db.AIConversation.DeleteInactiveBefore},
			{name: "变更记录", keep: changes.Keep, purge: db.ChangeEvents.DeleteBefore},
			{name: "剖析结果", keep: profiles.Retention, purge: db.Profile.DeleteBefore},
			{name: "工作负载的版本历史", keep: live.HistoryRetention, purge: db.CodeLocate.DeleteWorkloadRevisionsSeenBefore},
			// 已结束（退出、作废、过期）的登录会话，连同它的刷新令牌
			{name: "已结束的登录会话", keep: session.EndedRetention, purge: db.AuthSessions.DeleteEndedBefore},
		},
	}, nil
}

// Run 运行 Master
func (m *Master) Run(ctx context.Context) error {
	// 启动 Store
	if err := m.store.Start(); err != nil {
		return fmt.Errorf("failed to start store: %w", err)
	}

	// 启动 CommandBus
	if err := m.bus.Start(); err != nil {
		return fmt.Errorf("failed to start commandbus: %w", err)
	}

	// 启动 EventPersistService
	if err := m.eventPersist.Start(); err != nil {
		return fmt.Errorf("failed to start event persist: %w", err)
	}

	// 启动通知模块（管道恢复状态 + 心跳与 K8s 事件两个轮询来源）；先于 AIOps 引擎，事件变化一发布就有人接
	if err := m.alertManager.Start(); err != nil {
		return fmt.Errorf("failed to start alert manager: %w", err)
	}

	// 启动 AIOps 引擎
	if m.aiopsEngine != nil {
		if err := m.aiopsEngine.Start(ctx); err != nil {
			return fmt.Errorf("failed to start aiops engine: %w", err)
		}
		// 重启前还在等（或排队、查到一半）的自动调查接着定：须在引擎放回组之后、告警条件开始判断之前
		m.aiopsEnricher.ResumeAutoInvestigations(ctx)
	}

	// 方案：接着处理重启前没做完的，开始观察循环
	m.planner.Start()
	m.profileHints.Start()
	// 告警条件：从没关闭的条件事件接着管，开始每 30 秒的判断（在引擎启动之后）
	if err := m.conditions.Start(); err != nil {
		return fmt.Errorf("failed to start alert conditions: %w", err)
	}
	// 容量：启动后等一会儿算第一次
	m.capacity.Start()
	// 错误合并：每分钟刷新在线集群，每小时清理过了保留期的
	m.errorGroups.Start()

	// 只增不减的数据按保留期定期清理（随 ctx 结束）
	go runRetention(ctx, m.retentionJobs)

	// 执行结果没记下来的指令（重启丢了队列、结果写不进历史）记为结果未知，随 ctx 结束
	go m.lostResults.RunLostResultSweep(ctx)

	// 读回记下的服务名对应：须在开始收快照之前
	m.serviceWorkloads.Start(ctx)

	// 代码来源：读回镜像标注（读不回时照样启动，没读回的摘要会重读一次），开始后台任务（随 ctx 结束）
	if err := m.imageMeta.Load(ctx); err != nil {
		log.Warn("读回镜像标注失败，之后按需重读", "err", err)
	}
	go m.codeRefresher.Run(ctx)

	// 启动 AgentSDK
	if err := m.agentSDK.Start(); err != nil {
		return fmt.Errorf("failed to start agentsdk: %w", err)
	}

	// 启动 MCP 入口（未启用时跳过）：在网关之前，健康检查一能回就已经在监听
	if m.mcpEntry != nil {
		if err := m.mcpEntry.Start(); err != nil {
			return fmt.Errorf("failed to start mcp entry: %w", err)
		}
	}

	// 启动 Gateway
	if err := m.gateway.Start(); err != nil {
		return fmt.Errorf("failed to start gateway: %w", err)
	}

	// 自己的剖析端口（未配置时只记一句）
	if err := m.selfProfile.Start(); err != nil {
		return err
	}

	log.Info("Master 启动成功",
		"gateway_port", config.GlobalConfig.Server.GatewayPort,
		"agentsdk_port", config.GlobalConfig.Server.AgentSDKPort,
		"mcp_port", config.GlobalConfig.MCP.Port,
	)

	// 等待退出信号
	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, syscall.SIGINT, syscall.SIGTERM)
	<-sigCh

	// 优雅停止
	log.Info("正在关闭...")
	return m.Stop()
}

// Stop 停止 Master
func (m *Master) Stop() error {
	if err := m.selfProfile.Stop(); err != nil {
		log.Error("停止剖析端口失败", "err", err)
	}

	// 停止 MCP 入口
	if m.mcpEntry != nil {
		if err := m.mcpEntry.Stop(); err != nil {
			log.Error("停止 MCP 入口失败", "err", err)
		}
	}

	// 停止 Gateway
	if err := m.gateway.Stop(); err != nil {
		log.Error("停止 Gateway 失败", "err", err)
	}

	// 停止 AgentSDK
	if err := m.agentSDK.Stop(); err != nil {
		log.Error("停止 AgentSDK 失败", "err", err)
	}
	// 收下的快照处理完（检测、事件落库要用到后面才停的那几样），不再有新的变化进引擎
	m.processor.Stop()
	// 不再收快照之后，把服务名对应最后写一次库
	m.serviceWorkloads.Stop()

	// 按事件变化的流向从上游停到下游（各自等进行中的那一轮结束）：
	// 告警条件、错误合并往引擎送事件变化 → 引擎 → 引擎的订阅者（后台分析、复盘）与方案。
	// 下游先停的话，停机那几秒里进入恢复的事件补不上复盘记录、分析交回的建议落到已停的方案服务上
	m.conditions.Stop()
	m.capacity.Stop()
	m.errorGroups.Stop()
	if m.aiopsEngine != nil {
		if err := m.aiopsEngine.Stop(); err != nil {
			log.Error("停止 AIOps 引擎失败", "err", err)
		}
	}
	m.aiopsEnricher.Stop() // 关调查的入口、取消进行中的调查并限时等它们退出（在停方案服务与关库之前）
	m.postmortems.Stop()
	m.profileHints.Stop() // 先停建议，再停方案服务（建议落到方案服务上）
	m.planner.Stop()

	// 停止通知模块（两个轮询来源与管道）
	m.alertManager.Stop()

	// 停止 EventPersistService
	if err := m.eventPersist.Stop(); err != nil {
		log.Error("停止事件持久化服务失败", "err", err)
	}

	// 停止 CommandBus
	if err := m.bus.Stop(); err != nil {
		log.Error("停止 CommandBus 失败", "err", err)
	}

	// 停止 Store
	if err := m.store.Stop(); err != nil {
		log.Error("停止 Store 失败", "err", err)
	}

	// 关闭数据库（复发日志在引擎停止之后关：停机前最后一次补写还要删日志）
	if m.recurJournal != nil {
		if err := m.recurJournal.Close(); err != nil {
			log.Error("关闭复发日志库失败", "err", err)
		}
	}
	if err := m.database.Close(); err != nil {
		log.Error("关闭数据库失败", "err", err)
	}

	// 最后关 OpenTelemetry：把停止前产生的链路发完（采集器连不上时最多等 telemetryShutdownTimeout）
	shutdownCtx, cancel := context.WithTimeout(context.Background(), telemetryShutdownTimeout)
	defer cancel()
	if err := m.telemetry.Shutdown(shutdownCtx); err != nil {
		log.Warn("关闭 OpenTelemetry 导出失败", "err", err)
	}

	log.Info("Master 已停止")
	return nil
}

// telemetryShutdownTimeout 停止时等链路发完的上限
const telemetryShutdownTimeout = 5 * time.Second

// Store 获取 Store 实例（供测试使用）
func (m *Master) Store() datahub.Store {
	return m.store
}

// Bus 获取 CommandBus 实例（供测试使用）
func (m *Master) Bus() mq.CommandBus {
	return m.bus
}

// Database 获取 Database 实例（供测试使用）
func (m *Master) Database() *database.DB {
	return m.database
}

// Service 获取 Service 实例（供测试使用）
func (m *Master) Service() service.Service {
	return m.service
}

// ownAITools 「AI 应用」页按工具那一栏要的 AtlHyper 自己那几样：链路里报的身份、现在的工具清单（哪几个开放给 MCP、
// 哪几个是交报告用的）、审计与时间线里的记录
func ownAITools(cfg *config.AppConfig, names []string, mcpEnabled bool, stats database.AIToolStatsRepository) genai.OwnTools {
	service, namespace, env := telemetry.SelfIdentity(context.Background(), cfg.Telemetry)
	var exposed []string
	if mcpEnabled {
		exposed = mcpserver.ExposedToolNames()
	}
	own := genai.OwnTools{Self: model.ServiceIdentity{Name: service, Namespace: namespace, Environment: env}, Records: genai.NewOwnRecords(stats)}
	for _, name := range names {
		own.Tools = append(own.Tools, model.GenAIOwnTool{Name: name, MCP: slices.Contains(exposed, name)})
	}
	for _, name := range enricher.ReportToolNames() {
		own.Tools = append(own.Tools, model.GenAIOwnTool{Name: name, Report: true})
	}
	return own
}

// investigation_wiring.go 装配主控：调模型的服务、事件调查、方案与档位。

package atlhyper_master

import (
	"time"

	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/intake/chainsource"
	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/investigation"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/resolve/actions"
	"AtlHyper/atlhyper_master/self/config"
	"AtlHyper/atlhyper_master/self/writinglang"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/common/selfresource"
)

// investigatingParts 调模型的服务、查事件的与动手的
type investigatingParts struct {
	aiService       ai.AIService
	enricher        *investigation.Enricher
	writingLanguage *writinglang.Settings
	autonomy        *actions.AutonomyService
	evidence        *chainsource.AgentEvidenceReader
	planner         *actions.PlanService
}

// newInvestigating 调查与方案互相要用：调查先造，方案造好再接给它；两边都就绪了才订阅引擎的事件变化。
// 调查要读的其余几样此时还没造，由造它们的那几段接上
func newInvestigating(cfg *config.AppConfig, opsLocation *time.Location, data storageParts, engine aiops.Engine, reads stationReadParts) investigatingParts {
	// 初始化 AI Service（Enricher 依赖 AIService）
	aiService := ai.NewService(
		ai.ServiceConfig{BedrockRegion: cfg.AI.BedrockRegion},
		data.db.AIProvider, data.db.AIModel, data.db.AIRoleBudget,
		data.db.AIConversation, data.db.AIMessage,
	)
	log.Info("AI 服务初始化完成 (动态配置)")

	// 初始化 AIOps Enricher（通过 ai.AIService 接口调用 LLM，不再直接操作 investigate/llm）
	// 深度分析报告只有拥有 ai.analyze 的人能看：工具按这一级的权限授权，不多给
	analysisAudience := middleware.MinLevelFor(middleware.PermAIAnalyze)
	aiopsEnricher := investigation.NewEnricher(casefile.Sources{
		IncidentRepo: data.db.AIOpsIncident,
		ReportRepo:   data.db.AIReport,
		Store:        data.store,       // OTel 上下文丰富：读取 OTelSnapshot
		PodSeries:    reads.podMetrics, // 事件 Pod 的内存曲线进调查上下文（没采到时写明）
		NodeHistory:  reads.queries,    // 调查上下文的节点走势：快照盖不住起点前 2 小时时经 Agent 查节点历史
		Events:       data.db.Event,    // 持久化 K8s event 进入分析上下文
		TestTools:    cfg.TestTools.List(),

		AnalysisLevel: analysisAudience,
		AnalysisAllow: func(p string) bool {
			return middleware.Allowed(analysisAudience, middleware.Permission(p))
		},
	}, aiService)
	aiopsEnricher.SetMaxAutoInvestigations(cfg.AI.MaxAutoInvestigations)
	aiopsEnricher.EnableBackgroundTrigger(data.db.AIRoleBudget, opsLocation)
	aiopsEnricher.SetTimeZone(opsLocation) // 调查与复盘正文里的时间按运维时区写（与页面、通知一致）
	// 后台写作语言：后台调查、复盘起草、后台摘要与通知、邮件都按它（设置 · AI；对话跟提问人的界面语言）
	writingLanguage := writinglang.NewWritingLanguageSettings(data.db.Settings)
	aiopsEnricher.SetWritingLanguage(writingLanguage)
	// 方案（A1）：分析报告里带类型化改动的建议建成待批准方案；批准后由 Master 下发、观察、没达标改回去。
	// 建不建方案、哪些不等批准由档位（A2）决定；「限制」卡片的几项从各自的出处取
	autonomy := actions.NewAutonomyService(data.db.AIAutonomy, data.db.AIRoleBudget, model.AutonomyLimits{
		MaxRounds: ai.DefaultAnalyzeMaxRounds, MaxToolsPerRound: ai.MaxToolCallsPerRound, ToolTimeoutSeconds: int(cfg.AI.ToolTimeout / time.Second),
		ChatMinLevel: middleware.MinLevelFor(middleware.PermAIChat), MaxAutoInvestigations: cfg.AI.MaxAutoInvestigations,
	})
	ownNamespace := selfresource.K8sNamespaceOr(cfg.Telemetry.PodNamespace)
	autonomy.SetOwnNamespace(ownNamespace)
	aiopsEnricher.SetAutoModelGate(autonomy) // 0 档（只看）：自动摘要、自动调查都不调模型
	agentEvidence := chainsource.NewAgentEvidenceReader(reads.queries)
	planner := actions.NewPlanService(data.db.ActionPlans, reads.commands, data.store, data.db.AIOpsIncident, autonomy, data.db.Audit)
	// 成功条件按事件里出过的信号推（基线定平时上沿），期满时经 Agent 现查服务指标
	planner.SetCriteriaSources(actions.CriteriaSources{Signals: data.db.AIOpsIncident, Baselines: engine, Services: agentEvidence})
	planner.SetIncidentTimeline(data.db.AIOpsIncident) // 批准、执行完成与结果记进事件时间线
	planner.SetCommandRecords(data.db.Command)         // 结果没回来的重启期满时、主控重启后接手时按指令号核对指令历史
	// 调查给的方案按改动的对象挂到它自己的事件；新结论按报告认这起事件的调查更早给的方案
	planner.SetIncidentRouting(actions.IncidentRouting{Entities: data.db.AIOpsIncident, Reports: data.db.AIReport})
	// 自动执行前核对对象与事件有没有关系（后端自己的记录与依赖图），另拦系统命名空间与调到 0
	planner.SetAutoGuard(actions.AutoGuard{Records: data.db.AIOpsIncident, Graph: engine, OwnNamespace: ownNamespace})
	aiopsEnricher.SetPlanSink(planner)
	aiopsEnricher.SetPlanSource(planner)     // 事件里的方案（谁批准、改了什么、结果）进调查与复盘起草的上下文
	aiopsEnricher.SetCoGroups(engine)        // 同一时刻同一条检测开的几起归成一组：只自动调查代表那一起
	aiopsEnricher.SetLinks(engine)           // 拓扑归并的源头与受影响事件写进调查与复盘的上下文
	aiopsEnricher.SetIncidentDetails(engine) // 自动深度分析先等一小段，到点按事件详情判断很快自己恢复
	engine.SubscribeTransitions(aiopsEnricher.OnIncidentTransition)
	engine.SubscribeCoGroups(aiopsEnricher.OnCoGroupMember) // 代表有结论后又有组员加入：自动重查一次

	return investigatingParts{
		aiService: aiService, enricher: aiopsEnricher, writingLanguage: writingLanguage,
		autonomy: autonomy, evidence: agentEvidence, planner: planner,
	}
}

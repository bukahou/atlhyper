// AIOps 事件 AI 增强编排服务：入口与装配（后台分析见 summarize.go，深度分析见 analysis.go）
// 通过 ai.AIService 接口调用 LLM，不直接操作 investigate/llm 包
package investigation

import (
	"AtlHyper/atlhyper_master/services/entrypath"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/modeltime"
	"context"
	"sync"
	"time"

	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/investigation/report"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
	"AtlHyper/model/testtools"
)

var log = logger.Module("AIOps-Enricher")

// 默认配置
const (
	defaultCooldown       = 60 * time.Second // Rate Limit 冷却时间
	defaultMaxCache       = 200              // 最大缓存条目数
	defaultCacheTTL       = 24 * time.Hour   // 缓存 TTL
	rateLimitExpiry       = 1 * time.Hour    // Rate Limit 条目过期清理阈值
	maxConcurrentAnalysis = 3                // 最多同时进行的后台摘要数（深度调查另有名额，见 analysis_slots.go）
	analysisTimeout       = 5 * time.Minute  // 深度分析超时
)

// Enricher AIOps 事件 AI 增强编排服务
type Enricher struct {
	incidentRepo database.AIOpsIncidentRepository
	reportRepo   database.AIReportRepository // 报告持久化（可选）
	aiService    ai.AIService                // 通过接口调用 AI 能力
	store        datahub.Store               // 数据存储（读取 OTelSnapshot，可选）
	podSeries    PodSeriesReader             // 可选：事件 Pod 的内存曲线进调查上下文
	nodeHistory  AgentQuerySource            // 可选：调查上下文的节点走势在快照盖不住时经 Agent 查节点历史
	regroup      regroupOnce                 // 一组的代表因组员加入自动重查过的（每组最多一次）
	events       EventHistoryReader          // 持久化 K8s event（可选）
	notifyPolicy NotifyPolicyDescriber       // 可选：起草复盘时这起事件适用的通知策略
	// testTools 测试工具名单：调查上下文里去掉名单命名空间的对象；主体在其中的事件不自动调查（空 = 不藏）
	testTools testtools.List

	// 后台自动触发器（可选）
	bgTrigger *backgroundTrigger

	// location 给模型的事件时间按哪个时区写（运维时区，与页面、通知同一个显示时区）；nil = UTC
	location *time.Location

	// 并发信号量：限制同时进行的后台摘要数量
	concurrencySem chan struct{}

	// autoSlots 自动深度调查的名额（analysis_slots.go）；nil = 不限
	autoSlots autoSlots

	// Rate Limit: 同一事件在 cooldown 内不允许重复调用 LLM
	rateMu    sync.Mutex
	lastCalls map[string]time.Time // incidentID → 上次调用时间
	cooldown  time.Duration

	// 缓存: 已完结事件的 AI 结果
	cacheMu  sync.RWMutex
	cache    map[string]*cachedResult
	maxCache int
	cacheTTL time.Duration

	// 深度分析状态（内存）
	jobs *analysisJobs

	// 深度分析的工具授权：按报告读者的权限（nil = 工具一律拒绝）；analysisLevel 是这一级（自动触发时审计里记它）
	analysisAllow ai.PermissionCheck
	analysisLevel int
	plans         PlanSink                 // 可选：分析建议 → 方案
	planSource    PlanLister               // 可选：事件里的方案（批准、执行与结果）进上下文
	targets       ConditionTargetDescriber // 可选：条件开的事件，条件盯的对象进上下文
	probeTargets  ProbeTargetReader        // 可选：自带检测开的事件，检测目标的探测配置进上下文
	entryPaths    entrypath.IncidentPaths  // 可选：入口事件从外面到入口经过的组件进上下文
	platform      PlatformHealthReader     // 可选：节点与入口的事件，集群底层的四行进上下文
	writing       WritingLanguageSource    // 可选：后台调查与复盘的写作语言（不接按默认语言）
	coGroups      CoGroupHolds             // 可选：同一时刻一起出问题的一组只自动调查代表（不接时各查各的）
	links         LinkReader               // 可选：拓扑归并的源头与受影响事件进上下文
	autoGate      AutoModelGate            // 可选：档位（0 档不自动调模型；不接时照旧）
	details       IncidentDetailReader     // 可选：自动深度分析先等一小段，到点据此判断很快自己恢复（不接时不等）
	changes       ChangesReader            // 可选：上一份结论之后有没有新的变更（不接时自动深度分析不沿用上一份结论）
	tools         ToolInvoker              // 可选：初步看法的材料带上容器上一次运行的日志（last_run_logs.go）
	code          *codeContext             // 可选：调查上下文的「代码位置」一节与交报告时核对代码位置（不接时没有这一节）

	// life 生命周期（lifecycle.go）：Stop 关入口、取消进行中的调查并等它们退出，最多等 stopWait
	life     lifecycle
	stopWait time.Duration
}

// PlanLister 挂在一起事件上的方案（actions.Planner 满足）
type PlanLister interface {
	ListPlans(ctx context.Context, clusterID, incidentID string, finished int) (*model.PlanListing, error)
}

// SetPlanSource 接上方案：事件里的方案（谁批准、改了什么、结果）写进调查与复盘起草的上下文
func (e *Enricher) SetPlanSource(src PlanLister) { e.planSource = src }

// NewEnricher 创建 AIOps 事件 AI 增强编排服务
func NewEnricher(
	incidentRepo database.AIOpsIncidentRepository,
	reportRepo database.AIReportRepository,
	aiService ai.AIService,
) *Enricher {
	return &Enricher{
		incidentRepo:   incidentRepo,
		reportRepo:     reportRepo,
		aiService:      aiService,
		concurrencySem: make(chan struct{}, maxConcurrentAnalysis),
		lastCalls:      make(map[string]time.Time),
		cooldown:       defaultCooldown,
		cache:          make(map[string]*cachedResult),
		maxCache:       defaultMaxCache,
		cacheTTL:       defaultCacheTTL,
		jobs:           newAnalysisJobs(time.Now),
		life:           newLifecycle(),
		stopWait:       defaultStopWait,
	}
}

// NotifyPolicyDescriber 这起事件适用的通知策略：哪些变化会发通知，写成给人读的几行（从通知的实际配置与规则渲染）
type NotifyPolicyDescriber interface {
	DescribeIncidentPolicy(ctx context.Context, clusterID, severity string) ([]string, error)
}

// SetNotifyPolicy 起草复盘时把这起事件适用的通知策略交给模型（nil = 写明读不到）
func (e *Enricher) SetNotifyPolicy(describer NotifyPolicyDescriber) {
	e.notifyPolicy = describer
}

// SetStore 设置数据存储（用于读取 OTelSnapshot 丰富事件上下文）
func (e *Enricher) SetStore(store datahub.Store) {
	e.store = store
}

// PlanSink 收下分析建议的方案模块（actions.Planner 满足；本包不依赖它的实现）
type PlanSink interface {
	ProposeFromReport(ctx context.Context, clusterID, incidentID string, reportID int64, proposals []model.InvestigationProposal) error
	// ProposeForApproval 同 ProposeFromReport，但一律留在待批准（白名单里的也不自己执行）
	ProposeForApproval(ctx context.Context, clusterID, incidentID string, reportID int64, proposals []model.InvestigationProposal) error
	// SupersedeProposals 事件有了新的调查结论：更早报告里还待批准的方案作废
	SupersedeProposals(ctx context.Context, clusterID, incidentID string, reportID int64) error
	// TargetChecker 交报告时核对改动的对象与容器在不在集群里（没接上方案模块时不核对）
	report.TargetChecker
}

// SetPlanSink 分析报告存下后，把带类型化改动的建议交给方案模块
func (e *Enricher) SetPlanSink(sink PlanSink) { e.plans = sink }

// SetAnalysisToolPolicy 设置深度分析的工具授权（由组装方按「谁能看 AI 报告」决定）：level 是这一级，allow 是它的权限
func (e *Enricher) SetAnalysisToolPolicy(level int, allow ai.PermissionCheck) {
	e.analysisLevel, e.analysisAllow = level, allow
}

// requester 分析与复盘替谁做：手动发起的人；自动触发（nil）为 AtlHyper 自己，按被授权的那一级记
func (e *Enricher) requester(by *toolbase.Actor) toolbase.Actor {
	if by == nil || by.Kind != toolbase.ActorUser {
		return toolbase.SystemActor(e.analysisLevel)
	}
	return *by
}

// EnableBackgroundTrigger 启用后台自动触发器
//
// SetTestTools 设测试工具名单（装配期调用）
func (e *Enricher) SetTestTools(l testtools.List) { e.testTools = l }

// SetTimeZone 给模型的事件时间按这个时区写（运维时区 MASTER_TIMEZONE），并在证据最前面说明
func (e *Enricher) SetTimeZone(loc *time.Location) { e.location = loc }

// displayZone 交给模型的时间用的时区（没设时按 UTC，与上下文的说明一致）
func (e *Enricher) displayZone() *time.Location {
	if e.location == nil {
		return time.UTC
	}
	return e.location
}

// forModel 交给模型的用户消息：里面的 RFC 3339 时刻统一换到显示时区（各节已按它写，这里兜住快照等处带来的 UTC）
func (e *Enricher) forModel(prompt string) string { return modeltime.Localize(prompt, e.displayZone()) }

// location 是运维时区（MASTER_TIMEZONE），深度分析的定时窗口按它解读
func (e *Enricher) EnableBackgroundTrigger(budgetRepo database.AIRoleBudgetRepository, location *time.Location) {
	e.bgTrigger = newBackgroundTrigger(e, budgetRepo, location)
	log.Info("后台自动分析触发器已启用")
}

// OnIncidentTransition 订阅 AIOps 引擎的事件变化（Engine.SubscribeTransitions）：建事件与升级时触发后台分析；
// 严重度升高（单独升档，或复发时一起升的）交一次 severity_raised，是不是第一次够到深度分析的门槛在处理时判断。
// 引擎在快照处理主路径上同步调用，这里只把触发放进队列，队列满了就丢弃。
func (e *Enricher) OnIncidentTransition(transition aiops.IncidentTransition) {
	if e.bgTrigger == nil {
		return
	}
	if transition.Expected != nil && transition.Kind != aiops.TransitionCreated {
		return // 计划内的中断不自动调查；开立那次交一次，好在时间线记一条
	}
	if d := transition.Detector; d != nil && aiops.IsMachineDetector(d.Key) {
		return // 机器在集群外面，能查的只有它自己的几条曲线与日志，动不了手；盘剩多少是量出来的，看不到里面是什么：不自动调查，人可以手动查
	}
	if transition.Kind == aiops.TransitionRecurred {
		_ = e.bgTrigger.Submit(triggerEvent{IncidentID: transition.IncidentID, recurred: true}) // 队列满或已停止时 Submit 留痕，启动时再看一次
	}
	var trigger string
	switch transition.Kind {
	case aiops.TransitionCreated, aiops.TransitionExpectedOverdue: // 转成正常故障 = 从这时起当新开的一起
		trigger = TriggerIncidentCreated
	case aiops.TransitionEscalated:
		trigger = TriggerStateEscalated
	case aiops.TransitionSeverityRaised, aiops.TransitionRecurred:
		if transition.PreviousSeverity == "" {
			return // 复发时严重度没升
		}
		trigger = TriggerSeverityRaised
	default:
		return
	}
	e.bgTrigger.submitTransition(triggerEvent{IncidentID: transition.IncidentID, Severity: transition.Severity, Trigger: trigger, Recurrence: transition.Recurrence,
		FromSeverity: transition.PreviousSeverity, WeakOpening: transition.WeakOpening, Expected: transition.Expected != nil, NewVersionDown: transition.Serving != nil && transition.Serving.NewVersionDown, At: transition.At})
}

// 分析的触发来源（写入报告的 trigger 字段，前端据此显示触发方式）
const (
	TriggerIncidentCreated = "incident_created" // 自动调查：建事件时（后台分析；后台分析没做成时直接做的深度分析也记这个）
	TriggerStateEscalated  = "state_escalated"  // 自动调查：事件升级时（同上）
	// TriggerSeverityRaised 自动调查：严重度升档后第一次够到深度分析的自动门槛（开立时没到），只做深度分析、不另做摘要
	TriggerSeverityRaised = "severity_raised"
	TriggerManual         = "manual"          // 深度分析：用户点「深入调查」
	TriggerAutoEscalation = "auto_escalation" // 深度分析：后台分析做完后按角色预算配置自动带出
	TriggerAutoRegroup    = "auto_regroup"    // 深度分析：一组的代表有结论之后又有组员加入，自动重查一次（每组最多一次）
)

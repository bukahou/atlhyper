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

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/objectstate"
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
	// sources 写材料与判断要不要查都用的只读依赖（只此一份，各个 Set* 写进它的字段；casefile/sources.go）
	sources casefile.Sources

	aiService    ai.AIService          // 通过接口调用 AI 能力
	regroup      regroupOnce           // 一组的代表因组员加入自动重查过的（每组最多一次）
	notifyPolicy NotifyPolicyDescriber // 可选：起草复盘时这起事件适用的通知策略

	// 后台自动触发器（可选）
	bgTrigger *backgroundTrigger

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

	plans    PlanSink      // 可选：分析建议 → 方案
	coGroups CoGroupHolds  // 可选：同一时刻一起出问题的一组只自动调查代表（不接时各查各的）
	autoGate AutoModelGate // 可选：档位（0 档不自动调模型；不接时照旧）
	changes  ChangesReader // 可选：上一份结论之后有没有新的变更（不接时自动深度分析不沿用上一份结论）

	// life 生命周期（lifecycle.go）：Stop 关入口、取消进行中的调查并等它们退出，最多等 stopWait
	life     lifecycle
	stopWait time.Duration
}

// SetPlanSource 接上方案：事件里的方案（谁批准、改了什么、结果）写进调查与复盘起草的上下文
func (e *Enricher) SetPlanSource(src casefile.PlanLister) { e.sources.PlanSource = src }

// NewEnricher 创建 AIOps 事件 AI 增强编排服务
func NewEnricher(
	incidentRepo database.AIOpsIncidentRepository,
	reportRepo database.AIReportRepository,
	aiService ai.AIService,
) *Enricher {
	return &Enricher{
		sources:        casefile.Sources{IncidentRepo: incidentRepo, ReportRepo: reportRepo},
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
	e.sources.Store = store
}

// SetEventSource 注入持久化 event 读取（可选；未注入时上下文不出现该节）
func (e *Enricher) SetEventSource(reader casefile.EventHistoryReader) {
	e.sources.Events = reader
}

// SetConditionTargets 接上告警条件：条件开的事件，调查与复盘的上下文写出条件盯的对象（一种错误时是哪一种）
func (e *Enricher) SetConditionTargets(d casefile.ConditionTargetDescriber) { e.sources.Targets = d }

// SetProbeTargets 接上探测配置：自带检测开的事件，调查与复盘的上下文写出检测目标的路径、期望与门槛
func (e *Enricher) SetProbeTargets(r casefile.ProbeTargetReader) { e.sources.ProbeTargets = r }

// SetEntryPaths 接上入口路径：入口事件的调查与复盘上下文写出从外面到入口经过的组件
func (e *Enricher) SetEntryPaths(p entrypath.IncidentPaths) { e.sources.EntryPaths = p }

// SetLinks 接上归并关系：调查与复盘的上下文写明这起事件归到哪个源头下、或哪些事件归到它下面；
// 现在归在源头下的一起不另外自动调查（不接时都没有）
func (e *Enricher) SetLinks(r casefile.LinkReader) { e.sources.Links = r }

// SetPlatformHealth 接上集群底层的判断：节点与入口的事件，上下文里带上那四行
func (e *Enricher) SetPlatformHealth(r casefile.PlatformHealthReader) { e.sources.Platform = r }

// SetPodMetrics 接上 Pod 的资源曲线：调查上下文写事件 Pod 的内存走势，没采到时写明
func (e *Enricher) SetPodMetrics(r objectstate.PodSeriesReader) { e.sources.PodSeries = r }

// SetNodeHistory 接上经 Agent 的节点历史：调查上下文的节点走势在快照盖不住时查
func (e *Enricher) SetNodeHistory(src objectstate.AgentQuerySource) { e.sources.NodeHistory = src }

// SetTools 接上 AI 工具：初步看法的材料带上容器上一次运行的日志（不接时没有这一节）
func (e *Enricher) SetTools(t casefile.ToolInvoker) { e.sources.Tools = t }

// SetCodeLocations 接上定位到代码：调查与复盘的上下文多「代码位置」一节，交报告时核对代码位置（host 为 nil = 不核对路径与行）
func (e *Enricher) SetCodeLocations(locator casefile.CodeLocator, errs casefile.IncidentErrorReader, host codehost.CodeHost) {
	e.sources.Code = casefile.NewCodeContext(locator, errs, host)
}

// SetWritingLanguage 接上写作语言的设置；不接时按默认语言写
func (e *Enricher) SetWritingLanguage(src casefile.WritingLanguageSource) { e.sources.Writing = src }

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
	e.sources.AnalysisLevel, e.sources.AnalysisAllow = level, allow
}

// requester 分析与复盘替谁做：手动发起的人；自动触发（nil）为 AtlHyper 自己，按被授权的那一级记
func (e *Enricher) requester(by *toolbase.Actor) toolbase.Actor {
	if by == nil || by.Kind != toolbase.ActorUser {
		return toolbase.SystemActor(e.sources.AnalysisLevel)
	}
	return *by
}

// EnableBackgroundTrigger 启用后台自动触发器
//
// SetTestTools 设测试工具名单（装配期调用）
func (e *Enricher) SetTestTools(l testtools.List) { e.sources.TestTools = l }

// SetTimeZone 给模型的事件时间按这个时区写（运维时区 MASTER_TIMEZONE），并在证据最前面说明
func (e *Enricher) SetTimeZone(loc *time.Location) { e.sources.Location = loc }

// forModel 交给模型的用户消息：里面的 RFC 3339 时刻统一换到显示时区（各节已按它写，这里兜住快照等处带来的 UTC）
func (e *Enricher) forModel(prompt string) string {
	return modeltime.Localize(prompt, e.sources.DisplayZone())
}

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
		trigger = aiops.TriggerIncidentCreated
	case aiops.TransitionEscalated:
		trigger = aiops.TriggerStateEscalated
	case aiops.TransitionSeverityRaised, aiops.TransitionRecurred:
		if transition.PreviousSeverity == "" {
			return // 复发时严重度没升
		}
		trigger = aiops.TriggerSeverityRaised
	default:
		return
	}
	e.bgTrigger.submitTransition(triggerEvent{IncidentID: transition.IncidentID, Severity: transition.Severity, Trigger: trigger, Recurrence: transition.Recurrence,
		FromSeverity: transition.PreviousSeverity, WeakOpening: transition.WeakOpening, Expected: transition.Expected != nil, NewVersionDown: transition.Serving != nil && transition.Serving.NewVersionDown, At: transition.At})
}

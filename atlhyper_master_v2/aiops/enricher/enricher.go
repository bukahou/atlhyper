// atlhyper_master_v2/aiops/enricher/enricher.go
// AIOps 事件 AI 增强编排服务
// 通过 ai.AIService 接口调用 LLM，不直接操作 ai/llm 包
package enricher

import (
	"AtlHyper/atlhyper_master_v2/ai/modeltime"
	"AtlHyper/atlhyper_master_v2/entrypath"
	"AtlHyper/atlhyper_master_v2/model"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_master_v2/ai"
	"AtlHyper/atlhyper_master_v2/ai/prompts"
	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/datahub"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/apm"
)

var log = logger.Module("AIOps-Enricher")

// SummarizeResponse 事件摘要响应
type SummarizeResponse struct {
	IncidentID        string           `json:"incidentId"`
	Summary           string           `json:"summary"`
	RootCauseAnalysis string           `json:"rootCauseAnalysis"`
	Recommendations   []Recommendation `json:"recommendations"`
	SimilarIncidents  []SimilarMatch   `json:"similarIncidents"`
	GeneratedAt       int64            `json:"generatedAt"`
	ReportID          int64            `json:"reportId,omitempty"`
	FromCache         bool             `json:"fromCache"`
}

// Recommendation 处置建议
type Recommendation struct {
	Priority int    `json:"priority"`
	Action   string `json:"action"`
	Reason   string `json:"reason"`
	Impact   string `json:"impact"`
}

// SimilarMatch 相似事件匹配
type SimilarMatch struct {
	IncidentID string `json:"incidentId"`
	RootCause  string `json:"rootCause"`
	OccurredAt string `json:"occurredAt"`
}

// Token 预估常量
const (
	MaxPromptChars = 16000 // Prompt 最大字符数（~4000 tokens）
)

// 默认配置
const (
	defaultCooldown       = 60 * time.Second // Rate Limit 冷却时间
	defaultMaxCache       = 200              // 最大缓存条目数
	defaultCacheTTL       = 24 * time.Hour   // 缓存 TTL
	rateLimitExpiry       = 1 * time.Hour    // Rate Limit 条目过期清理阈值
	maxConcurrentAnalysis = 3                // 最多同时进行的后台分析数
	analysisTimeout       = 5 * time.Minute  // 深度分析超时
)

// 可缓存的事件状态（已结束，数据不再变化）
var cacheableStates = map[string]bool{
	"recovery": true,
	"stable":   true,
}

// cachedResult 缓存的 AI 分析结果
type cachedResult struct {
	response *SummarizeResponse
	cachedAt time.Time
}

// Enricher AIOps 事件 AI 增强编排服务
type Enricher struct {
	incidentRepo database.AIOpsIncidentRepository
	reportRepo   database.AIReportRepository // 报告持久化（可选）
	aiService    ai.AIService                // 通过接口调用 AI 能力
	store        datahub.Store               // 数据存储（读取 OTelSnapshot，可选）
	events       EventHistoryReader          // 持久化 K8s event（可选）

	// 后台自动触发器（可选）
	bgTrigger *backgroundTrigger

	// location 给模型的事件时间按哪个时区写（运维时区，与页面、通知同一个显示时区）；nil = UTC
	location *time.Location

	// 并发信号量：限制同时进行的后台分析数量
	concurrencySem chan struct{}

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
	writing       WritingLanguageSource    // 可选：后台调查与复盘的写作语言（不接按默认语言）
	coGroups      CoGroupHolds             // 可选：同一时刻一起出问题的一组只自动调查代表（不接时各查各的）
}

// PlanLister 挂在一起事件上的方案（actions.Planner 满足）
type PlanLister interface {
	List(ctx context.Context, clusterID, incidentID string) ([]*model.ActionPlan, error)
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
	}
}

// SetStore 设置数据存储（用于读取 OTelSnapshot 丰富事件上下文）
func (e *Enricher) SetStore(store datahub.Store) {
	e.store = store
}

// PlanSink 收下分析建议的方案模块（actions.Planner 满足；本包不依赖它的实现）
type PlanSink interface {
	ProposeFromReport(ctx context.Context, clusterID, incidentID string, reportID int64, proposals []model.InvestigationProposal) error
	// SupersedeProposals 事件有了新的调查结论：更早报告里还待批准的方案作废
	SupersedeProposals(ctx context.Context, clusterID, incidentID string, reportID int64) error
	// TargetChecker 交报告时核对改动的对象与容器在不在集群里（没接上方案模块时不核对）
	TargetChecker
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

// OnIncidentTransition 订阅 AIOps 引擎的事件变化（Engine.SubscribeTransitions）：建事件与升级时触发后台分析。
// 引擎在快照处理主路径上同步调用，这里只把触发放进队列，队列满了就丢弃。
func (e *Enricher) OnIncidentTransition(transition aiops.IncidentTransition) {
	if e.bgTrigger == nil {
		return
	}
	var trigger string
	switch transition.Kind {
	case aiops.TransitionCreated:
		trigger = TriggerIncidentCreated
	case aiops.TransitionEscalated:
		trigger = TriggerStateEscalated
	default:
		return
	}
	e.bgTrigger.Submit(triggerEvent{IncidentID: transition.IncidentID, Severity: transition.Severity, Trigger: trigger, Recurrence: transition.Recurrence})
}

// 分析的触发来源（写入报告的 trigger 字段，前端据此显示触发方式）
const (
	TriggerIncidentCreated = "incident_created" // 后台分析：建事件时
	TriggerStateEscalated  = "state_escalated"  // 后台分析：事件升级时
	TriggerManual          = "manual"           // 深度分析：用户点「深入调查」
	TriggerAutoEscalation  = "auto_escalation"  // 深度分析：事件升级后按角色预算配置自动触发
)

// MaxAnalysisNote 补充说明的上限（字符数，去掉首尾空白后）；随调查结果下发给页面
const MaxAnalysisNote = 500

// AnalysisRequest 发起一次深度分析
type AnalysisRequest struct {
	IncidentID string
	Trigger    string // Trigger*
	// RequestedBy 手动发起的人（自动触发为空）；记进报告与进行中的状态
	RequestedBy string
	// Requester 手动发起的人（审计与指令的下发者）；自动触发为 nil
	Requester *toolbase.Actor
	// Note 人补充的说明：只附在这一次发给模型的用户消息里（连同上一次的结论），记进报告
	Note string
}

// TriggerAnalysis 触发深度分析（异步）
// 同一事件已在分析中则不重复启动，返回 false；状态经 AnalysisStatus 查询
func (e *Enricher) TriggerAnalysis(req AnalysisRequest) bool {
	if !e.jobs.start(req) {
		log.Info("深度分析已在进行，忽略重复触发", "incident", req.IncidentID)
		return false
	}
	log.Info("触发深度分析", "incident", req.IncidentID, "trigger", req.Trigger, "by", req.RequestedBy, "withNote", req.Note != "")

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), analysisTimeout)
		defer cancel()

		err := e.runAnalysis(ctx, req)
		if err != nil {
			// 先落库再标结束：调查结果看到「不在进行中」时，没查完的那一条已经读得到
			job, _ := e.jobs.get(req.IncidentID)
			e.recordFailure(req.IncidentID, failureOf(aiops.InvestigationRoleAnalysis, req.Trigger, req.RequestedBy, req.Note, job.StartedAt, err), err)
		}
		e.jobs.finish(req.IncidentID, err)
		if err != nil {
			log.Error("深度分析失败", "incident", req.IncidentID, "code", ai.ErrorCode(err), "err", err)
		} else {
			log.Info("深度分析完成", "incident", req.IncidentID)
		}
	}()
	return true
}

// AnalysisStatus 某事件最近一次深度分析的状态（内存，重启即丢失）：用来看是否正在查与这一次的各步；
// 没查完的那一次以时间线里记下的为准（LatestAnalysisFailure）
func (e *Enricher) AnalysisStatus(incidentID string) (AnalysisJob, bool) {
	return e.jobs.get(incidentID)
}

// Stop 停止后台任务
func (e *Enricher) Stop() {
	if e.bgTrigger != nil {
		e.bgTrigger.Stop()
	}
}

// ==================== Summarize（background 角色）====================

// Summarize 生成事件 AI 摘要（用户手动触发）
// 优先查询已有报告，无报告时才调 LLM
func (e *Enricher) Summarize(ctx context.Context, incidentID string) (*SummarizeResponse, error) {
	// 优先查询已有 background 报告
	if e.reportRepo != nil {
		reports, err := e.reportRepo.ListByIncident(ctx, incidentID)
		if err == nil && len(reports) > 0 {
			for _, r := range reports {
				if r.Role == "background" {
					return reportToSummarizeResponse(r), nil
				}
			}
		}
	}

	// 无已有报告，调 LLM 生成
	result, ev, completeResult, err := e.summarizeCore(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	e.saveBackgroundReport(ctx, ev, result, "manual", completeResult)
	return result, nil
}

// SummarizeBackground 后台自动分析（指定 trigger 类型）
func (e *Enricher) SummarizeBackground(ctx context.Context, incidentID, trigger string) (*SummarizeResponse, error) {
	// 并发上限检查
	select {
	case e.concurrencySem <- struct{}{}:
		defer func() { <-e.concurrencySem }()
	default:
		return nil, fmt.Errorf("后台分析并发上限（%d），跳过", maxConcurrentAnalysis)
	}

	result, ev, completeResult, err := e.summarizeCore(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	e.saveBackgroundReport(ctx, ev, result, trigger, completeResult)
	return result, nil
}

// summarizeCore 核心分析流程（通过 ai.AIService.Complete 调用 LLM）；缓存命中时证据为 nil（不另存报告）
// 流程: 缓存 → Rate Limit → 查数据 → 构建 Prompt → LLM → 解析 → 缓存
func (e *Enricher) summarizeCore(ctx context.Context, incidentID string) (*SummarizeResponse, *incidentEvidence, *ai.CompleteResult, error) {
	// 1. 查缓存
	if cached := e.getCache(incidentID); cached != nil {
		log.Debug("缓存命中", "incident", incidentID)
		return cached, nil, nil, nil
	}

	// 2. Rate Limit 检查
	if err := e.checkRateLimit(incidentID); err != nil {
		return nil, nil, nil, err
	}

	// 3. 查齐证据 + 构建 Prompt（超限逐档截断）
	ev, err := e.assembleIncidentContext(ctx, incidentID)
	if err != nil {
		return nil, nil, nil, err
	}
	incident, historical := ev.incident, ev.historical
	prompt := e.buildPromptWithTruncation(ev)
	prompt.User = e.forModel(prompt.User + e.writingLanguageLine(ctx))

	// 6. 通过 ai.AIService 调用 LLM（预算扣减在 Complete 内部处理）
	completeResult, err := e.aiService.Complete(ctx, &ai.CompleteRequest{
		Role:         ai.RoleBackground,
		SystemPrompt: prompt.System,
		UserPrompt:   prompt.User,
	})
	if err != nil {
		return nil, nil, nil, fmt.Errorf("LLM 调用失败: %w", err)
	}

	log.Debug("LLM 响应", "incident", incidentID, "len", len(completeResult.Response))

	// 7. 解析结构化输出
	result, err := parseResponse(completeResult.Response, incidentID, historical)
	if err != nil {
		return nil, nil, nil, err
	}

	// 8. 更新 rate limit
	e.recordCall(incidentID)

	// 9. 缓存（已完结事件）
	if cacheableStates[incident.State] {
		e.setCache(incidentID, result)
	}

	return result, ev, completeResult, nil
}

// ==================== Analysis（analysis 角色）====================

// runAnalysis 执行深度分析（通过 ai.AIService.Analyze）
func (e *Enricher) runAnalysis(ctx context.Context, req AnalysisRequest) error {
	incidentID := req.IncidentID
	// 1. 查齐证据（与后台摘要同一份；深度分析可调工具，不截断）
	ev, err := e.assembleIncidentContext(ctx, incidentID)
	if err != nil {
		return err
	}
	incident := ev.incident
	incidentCtx := ev.promptContext(0)
	userPrompt := prompts.BuildAnalysisUserPrompt(incidentCtx)
	if req.Note != "" {
		prev, err := e.previousConclusion(ctx, incidentID)
		if err != nil {
			return err
		}
		userPrompt += prompts.BuildReinvestigationNote(req.RequestedBy, req.Note, prev)
	}
	userPrompt = e.forModel(userPrompt + e.writingLanguageLine(ctx))

	// 3. 调用 ai.AIService.Analyze（多轮 Tool Calling；模型调用 submit_report 交报告即收尾）
	box := &reportBox{}
	result, err := e.aiService.Analyze(ctx, &ai.AnalyzeRequest{
		ClusterID:    incident.ClusterID,
		Role:         ai.RoleAnalysis,
		Agent:        apm.GenAIAgentIncidentAnalysis,
		IncidentID:   incident.ID,
		SystemPrompt: prompts.BuildAnalysisPrompt(ai.MaxToolCallsPerRound, ReportName),
		UserPrompt:   userPrompt,
		Allow:        e.analysisAllow,
		Channel:      toolbase.ChannelAnalysis,
		Actor:        e.requester(req.Requester),
		Via:          toolbase.ViaIncident(incident.ID),
		TimeZone:     e.displayZone(),
		Finish:       newReportTool(box, incident.ID, e.plans, e.aiService.Tools().Names()...),
		OnStep:       func(step ai.AnalyzeStep) { e.jobs.addStep(incidentID, step) },
	})
	if err != nil {
		return fmt.Errorf("深度分析失败: %w", err)
	}

	// 4. 保存分析报告：只认 submit_report 交的结构化报告；模型只输出文字也算没交（⛔ 不从文字里解析成「改版前的报告」）
	rep := box.take()
	if rep == nil && result.ReportRejections > 0 {
		log.Warn("深度分析交的报告都被退回", "incident", incidentID, "rejections", result.ReportRejections, "toolCalls", result.ToolCalls)
		return &ai.ReportRejectedError{Rejections: result.ReportRejections, Issues: result.LastReportIssues}
	}
	if rep == nil {
		log.Warn("深度分析没有交报告", "incident", incidentID, "toolCalls", result.ToolCalls, "hasText", result.Response != "")
		return fmt.Errorf("%w（已使用 %d tokens，%d 轮 tool calls）", ai.ErrNoReport, result.InputTokens+result.OutputTokens, result.ToolCalls)
	}
	if err := e.saveAnalysisReport(ctx, req, ev, result, rep); err != nil {
		return err
	}

	log.Info("深度分析完成",
		"incident", incidentID,
		"tools", result.ToolCalls,
		"tokens", result.InputTokens+result.OutputTokens,
	)
	return nil
}

// saveAnalysisReport 保存深度分析报告：rep 是 submit_report 交的结构化报告（为 nil 时从最后那段文字解析，旧的做法）。
// 存下后先作废这起事件更早报告里还待批准的方案，再按这份建方案
func (e *Enricher) saveAnalysisReport(ctx context.Context, req AnalysisRequest, ev *incidentEvidence, result *ai.AnalyzeResult, rep *report) error {
	if e.reportRepo == nil {
		return nil
	}
	incident := ev.incident
	incidentID := req.IncidentID

	var parsed *SummarizeResponse
	var findings, proposals string
	if rep != nil {
		var err error
		if findings, proposals, err = storedReport(rep); err != nil {
			return err
		}
		parsed = reportAsSummary(rep, incidentID)
	} else {
		parsed = parseAnalysisResult(result.Response, incidentID)
	}

	recsJSON, err := json.Marshal(parsed.Recommendations)
	if err != nil {
		return fmt.Errorf("序列化建议: %w", err)
	}
	stepsJSON, err := json.Marshal(result.Steps)
	if err != nil {
		return fmt.Errorf("序列化调查步骤: %w", err)
	}

	report := &database.AIReport{
		IncidentID:         incidentID,
		ClusterID:          incident.ClusterID,
		Role:               "analysis",
		Trigger:            req.Trigger,
		RequestedBy:        req.RequestedBy,
		Note:               req.Note,
		Summary:            parsed.Summary,
		RootCauseAnalysis:  parsed.RootCauseAnalysis,
		Recommendations:    string(recsJSON),
		InvestigationSteps: string(stepsJSON),
		Findings:           findings,
		Proposals:          proposals,
		ProviderName:       result.ProviderName,
		Model:              result.Model,
		InputTokens:        result.InputTokens,
		OutputTokens:       result.OutputTokens,
		DurationMs:         result.Duration.Milliseconds(),
		IncidentSeverity:   incident.Severity,
		IncidentMembers:    len(ev.entities),
		CreatedAt:          time.Now(),
	}

	if err := e.reportRepo.Create(ctx, report); err != nil {
		return fmt.Errorf("保存分析报告: %w", err)
	}
	if e.plans != nil {
		// 方案的增减不影响报告本身（报告已存下），记日志
		if err := e.plans.SupersedeProposals(ctx, incident.ClusterID, incidentID, report.ID); err != nil {
			log.Warn("作废更早报告的待批准方案失败", "incident", incidentID, "err", err)
		}
	}
	if rep != nil && e.plans != nil {
		if err := e.plans.ProposeFromReport(ctx, incident.ClusterID, incidentID, report.ID, rep.Proposals); err != nil {
			log.Warn("从分析建议建方案失败", "incident", incidentID, "err", err)
		}
	}
	return nil
}

// previousConclusion 这起事件上一次深度分析的结论（新的在前取第一份）；没有时 nil
func (e *Enricher) previousConclusion(ctx context.Context, incidentID string) (*prompts.PreviousConclusion, error) {
	if e.reportRepo == nil {
		return nil, nil
	}
	reports, err := e.reportRepo.ListByIncident(ctx, incidentID)
	if err != nil {
		return nil, fmt.Errorf("读事件 %s 以前的分析报告: %w", incidentID, err)
	}
	for _, r := range reports {
		if r.Role != "analysis" {
			continue
		}
		prev := &prompts.PreviousConclusion{At: modeltime.Stamp(r.CreatedAt, e.location), RootCause: r.RootCauseAnalysis, Confidence: -1}
		if r.Findings != "" {
			var f model.InvestigationFindings
			if err := json.Unmarshal([]byte(r.Findings), &f); err != nil {
				return nil, fmt.Errorf("报告 %d 的结论: %w", r.ID, err)
			}
			prev.RootCause, prev.Confidence = f.RootCause.Statement, f.Confidence
			for _, p := range f.Open {
				prev.Open = append(prev.Open, p.Statement)
			}
			var proposals []model.InvestigationProposal
			if r.Proposals != "" {
				if err := json.Unmarshal([]byte(r.Proposals), &proposals); err != nil {
					return nil, fmt.Errorf("报告 %d 的建议: %w", r.ID, err)
				}
			}
			for _, p := range proposals {
				if p.Change != nil {
					prev.Proposals = append(prev.Proposals, p.Title)
				}
			}
		}
		return prev, nil
	}
	return nil, nil
}

// reportAsSummary 结构化报告也写进旧的三列（总结、根因分析、建议），旧界面与报告列表照常能看
func reportAsSummary(r *report, incidentID string) *SummarizeResponse {
	recs := make([]Recommendation, len(r.Proposals))
	for i, p := range r.Proposals {
		recs[i] = Recommendation{Priority: i + 1, Action: p.Title, Reason: p.Rationale}
	}
	return &SummarizeResponse{
		IncidentID:        incidentID,
		Summary:           r.Summary,
		RootCauseAnalysis: r.RootCause.Statement,
		Recommendations:   recs,
		GeneratedAt:       time.Now().UnixMilli(),
	}
}

// parseAnalysisResult 从 LLM 输出中解析分析报告
func parseAnalysisResult(raw, incidentID string) *SummarizeResponse {
	jsonStr := extractJSON(raw)

	var parsed struct {
		Summary           string `json:"summary"`
		RootCauseAnalysis string `json:"rootCauseAnalysis"`
		Recommendations   []struct {
			Priority int    `json:"priority"`
			Action   string `json:"action"`
			Reason   string `json:"reason"`
			Impact   string `json:"impact"`
		} `json:"recommendations"`
		Confidence float64 `json:"confidence"`
	}

	if err := unmarshalLLMJSON(jsonStr, &parsed); err != nil {
		return &SummarizeResponse{
			IncidentID:  incidentID,
			Summary:     raw,
			GeneratedAt: time.Now().UnixMilli(),
		}
	}

	recs := make([]Recommendation, len(parsed.Recommendations))
	for i, r := range parsed.Recommendations {
		recs[i] = Recommendation{
			Priority: r.Priority,
			Action:   r.Action,
			Reason:   r.Reason,
			Impact:   r.Impact,
		}
	}

	return &SummarizeResponse{
		IncidentID:        incidentID,
		Summary:           parsed.Summary,
		RootCauseAnalysis: parsed.RootCauseAnalysis,
		Recommendations:   recs,
		GeneratedAt:       time.Now().UnixMilli(),
	}
}

// ==================== Rate Limit ====================

func (e *Enricher) checkRateLimit(incidentID string) error {
	e.rateMu.Lock()
	defer e.rateMu.Unlock()

	now := time.Now()
	for id, t := range e.lastCalls {
		if now.Sub(t) > rateLimitExpiry {
			delete(e.lastCalls, id)
		}
	}

	if last, ok := e.lastCalls[incidentID]; ok {
		remaining := e.cooldown - now.Sub(last)
		if remaining > 0 {
			return fmt.Errorf("请等待 %d 秒后再试", int(remaining.Seconds())+1)
		}
	}
	return nil
}

func (e *Enricher) recordCall(incidentID string) {
	e.rateMu.Lock()
	defer e.rateMu.Unlock()
	e.lastCalls[incidentID] = time.Now()
}

// ==================== 结果缓存 ====================

func (e *Enricher) getCache(incidentID string) *SummarizeResponse {
	e.cacheMu.RLock()
	entry, ok := e.cache[incidentID]
	e.cacheMu.RUnlock()

	if !ok {
		return nil
	}
	if time.Since(entry.cachedAt) > e.cacheTTL {
		e.cacheMu.Lock()
		delete(e.cache, incidentID)
		e.cacheMu.Unlock()
		return nil
	}
	return entry.response
}

func (e *Enricher) setCache(incidentID string, resp *SummarizeResponse) {
	e.cacheMu.Lock()
	defer e.cacheMu.Unlock()

	if len(e.cache) >= e.maxCache {
		var oldestID string
		var oldestTime time.Time
		for id, entry := range e.cache {
			if oldestID == "" || entry.cachedAt.Before(oldestTime) {
				oldestID = id
				oldestTime = entry.cachedAt
			}
		}
		if oldestID != "" {
			delete(e.cache, oldestID)
		}
	}

	e.cache[incidentID] = &cachedResult{
		response: resp,
		cachedAt: time.Now(),
	}
}

// ==================== Prompt 构建 ====================

// buildPromptWithTruncation 构建 Prompt，超限时逐档截断（档位见 evidence.go truncLevels）
func (e *Enricher) buildPromptWithTruncation(ev *incidentEvidence) *prompts.PromptPair {
	maxChars := MaxPromptChars
	warnChars := maxChars * 3 / 4

	var prompt *prompts.PromptPair
	var totalChars int
	for level := range truncLevels {
		prompt = prompts.BuildBackgroundPrompt(ev.promptContext(level))
		totalChars = len(prompt.System) + len(prompt.User)
		if level == 0 && totalChars > warnChars {
			log.Warn("Prompt 较长", "chars", totalChars, "warn_threshold", warnChars)
		}
		if totalChars <= maxChars {
			if level > 0 {
				log.Info("Prompt 截断成功", "chars", totalChars, "level", level)
			}
			return prompt
		}
		if level == 0 {
			log.Warn("Prompt 超限，开始截断", "chars", totalChars, "max", maxChars)
		}
	}

	log.Warn("Prompt 截断后仍超限（兜底返回）", "chars", totalChars)
	return prompt
}

// ==================== 报告持久化 ====================

// reportToSummarizeResponse 将 DB 报告转换为 SummarizeResponse
func reportToSummarizeResponse(r *database.AIReport) *SummarizeResponse {
	resp := &SummarizeResponse{
		IncidentID:        r.IncidentID,
		Summary:           r.Summary,
		RootCauseAnalysis: r.RootCauseAnalysis,
		GeneratedAt:       r.CreatedAt.UnixMilli(),
		ReportID:          r.ID,
		FromCache:         true,
	}

	if r.Recommendations != "" {
		var recs []Recommendation
		if err := json.Unmarshal([]byte(r.Recommendations), &recs); err == nil {
			resp.Recommendations = recs
		}
	}
	if resp.Recommendations == nil {
		resp.Recommendations = []Recommendation{}
	}

	if r.SimilarIncidents != "" {
		var sims []SimilarMatch
		if err := json.Unmarshal([]byte(r.SimilarIncidents), &sims); err == nil {
			resp.SimilarIncidents = sims
		}
	}
	if resp.SimilarIncidents == nil {
		resp.SimilarIncidents = []SimilarMatch{}
	}

	return resp
}

// saveBackgroundReport 持久化 background 分析报告
func (e *Enricher) saveBackgroundReport(ctx context.Context, ev *incidentEvidence, result *SummarizeResponse, trigger string, cr *ai.CompleteResult) {
	if e.reportRepo == nil || ev == nil || ev.incident == nil {
		return
	}
	incident := ev.incident

	recsJSON, _ := json.Marshal(result.Recommendations)
	similarsJSON, _ := json.Marshal(result.SimilarIncidents)

	report := &database.AIReport{
		IncidentID:        incident.ID,
		ClusterID:         incident.ClusterID,
		Role:              "background",
		Trigger:           trigger,
		Summary:           result.Summary,
		RootCauseAnalysis: result.RootCauseAnalysis,
		Recommendations:   string(recsJSON),
		SimilarIncidents:  string(similarsJSON),
		IncidentSeverity:  incident.Severity,
		IncidentMembers:   len(ev.entities),
		CreatedAt:         time.Now(),
	}

	if cr != nil {
		report.ProviderName = cr.ProviderName
		report.Model = cr.Model
		report.InputTokens = cr.InputTokens
		report.OutputTokens = cr.OutputTokens
		report.DurationMs = cr.Duration.Milliseconds()
	}

	if err := e.reportRepo.Create(ctx, report); err != nil {
		log.Warn("保存 AI 报告失败", "incident", incident.ID, "err", err)
	}
}

// ==================== JSON 解析 ====================

// parseResponse 解析 background LLM 响应为结构化结果
func parseResponse(raw string, incidentID string, historical []*database.AIOpsIncident) (*SummarizeResponse, error) {
	jsonStr := extractJSON(raw)

	var parsed struct {
		Summary           string `json:"summary"`
		RootCauseAnalysis string `json:"rootCauseAnalysis"`
		Recommendations   []struct {
			Priority int    `json:"priority"`
			Action   string `json:"action"`
			Reason   string `json:"reason"`
			Impact   string `json:"impact"`
		} `json:"recommendations"`
		SimilarPattern string `json:"similarPattern"`
	}

	if err := unmarshalLLMJSON(jsonStr, &parsed); err != nil {
		return &SummarizeResponse{
			IncidentID:       incidentID,
			Summary:          raw,
			SimilarIncidents: buildSimilarMatches(historical),
			GeneratedAt:      time.Now().UnixMilli(),
		}, nil
	}

	recommendations := make([]Recommendation, len(parsed.Recommendations))
	for i, r := range parsed.Recommendations {
		recommendations[i] = Recommendation{
			Priority: r.Priority,
			Action:   r.Action,
			Reason:   r.Reason,
			Impact:   r.Impact,
		}
	}

	return &SummarizeResponse{
		IncidentID:        incidentID,
		Summary:           parsed.Summary,
		RootCauseAnalysis: parsed.RootCauseAnalysis,
		Recommendations:   recommendations,
		SimilarIncidents:  buildSimilarMatches(historical),
		GeneratedAt:       time.Now().UnixMilli(),
	}, nil
}

// extractJSON 从 LLM 输出中提取 JSON 内容
func extractJSON(text string) string {
	if start := strings.Index(text, "```json"); start != -1 {
		jsonStart := start + 7
		if end := strings.Index(text[jsonStart:], "```"); end != -1 {
			return strings.TrimSpace(text[jsonStart : jsonStart+end])
		}
	}
	if start := strings.Index(text, "```"); start != -1 {
		codeStart := start + 3
		if end := strings.Index(text[codeStart:], "```"); end != -1 {
			candidate := strings.TrimSpace(text[codeStart : codeStart+end])
			if len(candidate) > 0 && candidate[0] == '{' {
				return candidate
			}
		}
	}
	if start := strings.Index(text, "{"); start != -1 {
		if end := strings.LastIndex(text, "}"); end > start {
			return text[start : end+1]
		}
	}
	return text
}

// buildSimilarMatches 从历史事件构建相似事件列表
func buildSimilarMatches(historical []*database.AIOpsIncident) []SimilarMatch {
	if len(historical) == 0 {
		return []SimilarMatch{}
	}

	matches := make([]SimilarMatch, 0, len(historical))
	for _, inc := range historical {
		matches = append(matches, SimilarMatch{
			IncidentID: inc.ID,
			RootCause:  inc.RootCause,
			OccurredAt: inc.StartedAt.Format(time.RFC3339),
		})
	}
	return matches
}

// excludeIncident 从历史列表中去掉当前事件本身（按根因实体查询会把它自己查出来）
func excludeIncident(list []*database.AIOpsIncident, id string) []*database.AIOpsIncident {
	out := make([]*database.AIOpsIncident, 0, len(list))
	for _, inc := range list {
		if inc.ID != id {
			out = append(out, inc)
		}
	}
	return out
}

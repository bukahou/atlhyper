// atlhyper_master_v2/aiops/enricher/analysis.go
// 深度分析（analysis 角色）：异步发起、多轮工具调用、只认交报告的工具交的结构化报告
package enricher

import (
	"AtlHyper/atlhyper_master_v2/ai"
	"AtlHyper/atlhyper_master_v2/ai/prompts"
	"AtlHyper/atlhyper_master_v2/ai/toolbase"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/apm"
	"context"
	"encoding/json"
	"fmt"
	"time"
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
	// alongside 自动调查里与它并行的那次摘要（没有为 nil）：落库（报告或没查完）那一刻摘要已确定没做成，就记成这次开立 / 升级的触发
	alongside *summaryRun
	// heldDetail 先等了一小段、到点读的事件详情（没等的为 nil）：最后判断是不是很快自己恢复（analysis_hold.go）
	heldDetail *aiops.IncidentDetail
}

// recountAnalysisAsAuto 摘要在深度分析落库之后才没做成：那份深度分析（auto_escalation）改记成这次开立 / 升级的触发，
// 这次自动调查按它计数（复发限次、按对象每天上限）。改不成只能留日志：深度分析本身已存下
func (e *Enricher) recountAnalysisAsAuto(reportID int64, evt triggerEvent) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	n, err := e.reportRepo.ReplaceTrigger(ctx, reportID, TriggerAutoEscalation, evt.Trigger)
	switch {
	case err != nil:
		log.Error("摘要没做成，已存下的深度分析没能改记成这次的自动调查（复发限次与每天上限会少数这一次）",
			"incident", evt.IncidentID, "report", reportID, "trigger", evt.Trigger, "err", err)
	case n == 0:
		log.Warn("摘要没做成，已存下的深度分析已不是 auto_escalation，没有改记", "incident", evt.IncidentID, "report", reportID)
	default:
		log.Info("摘要没做成，已存下的深度分析改记成这次的自动调查", "incident", evt.IncidentID, "report", reportID, "trigger", evt.Trigger)
	}
}

// recordedTrigger 报告与没查完那一条记的触发
func (r AnalysisRequest) recordedTrigger() string {
	if r.alongside != nil && r.alongside.failedSoFar() {
		return r.alongside.evt.Trigger
	}
	return r.Trigger
}

// TriggerAnalysis 触发深度分析（异步）
// 同一事件已在分析中、或主控正在停止则不启动，返回 false；状态经 AnalysisStatus 查询。
// 自动的同时最多查几起（SetMaxAutoInvestigations），满了就排队；人点的不排队、不占名额
func (e *Enricher) TriggerAnalysis(req AnalysisRequest) bool {
	if !e.beginRun() {
		log.Warn("主控正在停止，不再开始深度分析", "incident", req.IncidentID, "trigger", req.Trigger)
		return false
	}
	release, free := e.autoSlots.tryAcquire(req)
	queuedBehind := 0
	if !free {
		queuedBehind = cap(e.autoSlots)
	}
	entry := e.jobs.start(req, queuedBehind)
	if entry == nil {
		release()
		e.life.runs.Done()
		log.Info("深度分析已在进行，忽略重复触发", "incident", req.IncidentID)
		return false
	}
	log.Info("触发深度分析", "incident", req.IncidentID, "trigger", req.Trigger, logger.KeyActor, req.RequestedBy, "withNote", req.Note != "", "queued", !free)

	go func() {
		defer e.life.runs.Done()
		if !free {
			var started bool
			if release, started = e.waitForSlot(entry); !started {
				return
			}
		}
		defer release()
		ctx, cancel := context.WithTimeout(e.lifetime(), analysisTimeout)
		defer cancel()

		err := e.runAnalysis(ctx, req)
		if err != nil && e.stopping() {
			// 停机打断（或停止后才回来）的不记「没有完成」：与后台摘要同一个规矩，重启后按没做的再定
			e.jobs.finish(req.IncidentID, err)
			log.Info("停机，深度分析中断，不保存", "incident", req.IncidentID, "err", err)
			return
		}
		if err != nil {
			// 先落库再标结束：调查结果看到「不在进行中」时，没查完的那一条已经读得到
			job, _ := e.jobs.get(req.IncidentID)
			e.recordFailure(req.IncidentID, failureOf(aiops.InvestigationRoleAnalysis, req.recordedTrigger(), req.RequestedBy, req.Note, job.StartedAt, err), err)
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
		prev, err := e.previousConclusion(ctx, ev)
		if err != nil {
			return err
		}
		userPrompt += prompts.BuildReinvestigationNote(req.RequestedBy, req.Note, prev)
	}
	userPrompt = e.forModel(userPrompt + e.writingLanguageLine(ctx))

	// 3. 调用 ai.AIService.Analyze（多轮 Tool Calling；模型调用 submit_report 交报告即收尾）
	box := &reportBox{}
	run, code := e.reportCodeFor(ev)
	result, err := e.aiService.Analyze(ctx, &ai.AnalyzeRequest{
		ClusterID:  incident.ClusterID,
		Role:       ai.RoleAnalysis,
		Agent:      apm.GenAIAgentIncidentAnalysis,
		IncidentID: incident.ID,
		SystemPromptFor: func(offered func(string) bool) string {
			return prompts.BuildAnalysisPrompt(ai.MaxToolCallsPerRound, ReportName, codeReading(true), offered)
		},
		UserPrompt: userPrompt,
		Allow:      e.analysisAllow,
		Channel:    toolbase.ChannelAnalysis,
		Actor:      e.requester(req.Requester),
		Via:        toolbase.ViaIncident(incident.ID),
		TimeZone:   e.displayZone(),
		Finish:     newReportTool(box, incident.ID, e.plans, code, e.aiService.Tools().Names()...),
		// 代码两栏另用一个不开 strict 的工具先交：并进交报告的 strict 结构时厂商编出的语法太大、整次调用被拒
		ReportParts: []*toolkit.Tool{newCodeFindingsTool(box, code, e.aiService.Tools().Names()...)},
		Run:         run,
		OnStep:      func(step ai.AnalyzeStep) { e.jobs.addStep(incidentID, step) },
	})
	if err != nil {
		return fmt.Errorf("深度分析失败: %w", err)
	}

	// 4. 保存分析报告：只认 submit_report 交的结构化报告；没交上的按结束原因（ai.AnalyzeEnd）记失败
	// （模型只输出文字也算没交，⛔ 不从文字里解析成「改版前的报告」）
	if err := result.EndError(); err != nil {
		log.Warn("深度分析没有交上报告", "incident", incidentID, "end", result.End, "rejections", result.ReportRejections,
			"toolCalls", result.ToolCalls, "requested", result.RequestedCalls, "hasText", result.Response != "")
		return err
	}
	rep := box.take()
	if rep == nil {
		return fmt.Errorf("%w：结束原因 %s 却没收到报告", ai.ErrNoReport, result.End)
	}
	if err := e.saveUnlessStopping(ctx, func(ctx context.Context) error { return e.saveAnalysisReport(ctx, req, ev, result, rep) }); err != nil {
		return err
	}

	log.Info("深度分析完成",
		"incident", incidentID,
		"tools", result.ToolCalls,
		"requested", result.RequestedCalls,
		"tokens", result.InputTokens+result.OutputTokens,
	)
	return nil
}

// saveAnalysisReport 保存深度分析报告：rep 是 submit_report 交的结构化报告（为 nil 时从最后那段文字解析，旧的做法）。
// 存下后先作废这起事件更早报告里还待批准的方案，再按这份建方案；查的时候事件已恢复或又开始新的一轮的只存报告（标明，见 createReport）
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

	current := false
	create := func(trigger string) (int64, error) {
		report.Trigger = trigger
		var err error
		current, err = e.createReport(ctx, report, ev)
		return report.ID, err
	}
	if req.alongside != nil {
		err = req.alongside.saveAnalysis(req.Trigger, create)
	} else {
		_, err = create(req.Trigger)
	}
	if err != nil {
		return fmt.Errorf("保存分析报告: %w", err)
	}
	if !current {
		return nil // 查的时候事件已变了样子：不据此作废别的方案，也不建新方案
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

// previousConclusion 这起事件上一次深度分析的结论；没有时 nil
func (e *Enricher) previousConclusion(ctx context.Context, ev *incidentEvidence) (*prompts.PreviousConclusion, error) {
	if e.reportRepo == nil {
		return nil, nil
	}
	incidentID := ev.incident.ID
	reports, err := e.reportRepo.ListByIncident(ctx, incidentID)
	if err != nil {
		return nil, fmt.Errorf("读事件 %s 以前的分析报告: %w", incidentID, err)
	}
	r := database.LatestReport(reports, ai.RoleAnalysis, nil)
	if r == nil {
		return nil, nil
	}
	prev := &prompts.PreviousConclusion{At: asOfNote(r, ev.incident, ev.timeline, e.location), RootCause: r.RootCauseAnalysis, Confidence: -1}
	if r.Findings == "" {
		return prev, nil
	}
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
	return prev, nil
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

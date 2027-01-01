// 后台分析（事件摘要，background 角色）：人点的与自动触发的都走 summarizeCore；报告存成 background
package investigation

import (
	"AtlHyper/atlhyper_master/investigate/ai"
	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/investigate/investigation/report"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// SummarizeResponse 事件的初步看法
type SummarizeResponse struct {
	IncidentID string `json:"incidentId"`
	// QuickLook 按结构交的几样；以前存的没有结构，只有 Text
	QuickLook        *model.QuickLookFindings `json:"quickLook,omitempty"`
	Text             string                   `json:"text,omitempty"`
	SimilarIncidents []casefile.SimilarMatch  `json:"similarIncidents"`
	GeneratedAt      int64                    `json:"generatedAt"`
	// AsOf 按几点的情况写的（开始取证据的时刻，RFC 3339）
	AsOf      string `json:"asOf"`
	ReportID  int64  `json:"reportId,omitempty"`
	FromCache bool   `json:"fromCache"`
}

// ==================== Summarize（background 角色）====================

// Summarize 生成事件 AI 摘要（用户手动触发）：这一轮里已有摘要时直接给那一份，还没有、或已有的是上一轮的才调 LLM
func (e *Enricher) Summarize(ctx context.Context, incidentID string) (*SummarizeResponse, error) {
	if e.sources.ReportRepo != nil {
		reports, err := e.sources.ReportRepo.ListByIncident(ctx, incidentID)
		if err != nil {
			return nil, fmt.Errorf("读事件 %s 已有的摘要: %w", incidentID, err)
		}
		if r := database.LatestReport(reports, ai.RoleBackground, nil); r != nil {
			round, err := e.currentRound(ctx, incidentID)
			if err != nil {
				return nil, err
			}
			if !casefile.FromEarlierRound(r.AsOf(), round) {
				return reportToSummarizeResponse(r)
			}
			log.Info("已有的摘要是上一轮的，重新做", "incident", incidentID, "report", r.ID, "asOf", r.AsOf().UTC(), "round", round.UTC())
		}
	}

	result, ev, completeResult, err := e.summarizeCore(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	e.saveBackgroundReport(ctx, ev, result, "manual", completeResult)
	return result, nil
}

// SummarizeBackground 后台自动分析（指定 trigger 类型）
func (e *Enricher) SummarizeBackground(ctx context.Context, incidentID, trigger string) (*SummarizeResponse, error) {
	// 同时进行的已满：等空位，等待受 ctx 的时限约束（自动触发由一个协程按队列做，正常不会满）；没等到为 ai.ErrBackgroundBusy
	select {
	case e.concurrencySem <- struct{}{}:
		defer func() { <-e.concurrencySem }()
	case <-ctx.Done():
		return nil, fmt.Errorf("%w（%d 个），没等到空位: %w", ai.ErrBackgroundBusy, maxConcurrentAnalysis, ctx.Err())
	}

	result, ev, completeResult, err := e.summarizeCore(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	// 停止后才回来的摘要不存（调用方按停机打断处理，不记「没有完成」）
	if err := e.saveUnlessStopping(ctx, func(ctx context.Context) error {
		e.saveBackgroundReport(ctx, ev, result, trigger, completeResult)
		return nil
	}); err != nil {
		return nil, err
	}
	return result, nil
}

// summarizeCore 核心分析流程（通过 ai.AIService.Complete 调用 LLM）；缓存命中时证据为 nil（不另存报告）
// 流程: 缓存 → Rate Limit → 查数据 → 构建 Prompt → LLM 按结构交 → 缓存
func (e *Enricher) summarizeCore(ctx context.Context, incidentID string) (*SummarizeResponse, *casefile.IncidentEvidence, *ai.CompleteResult, error) {
	// 1. 查缓存（上一轮的不用）
	if cached := e.getCache(incidentID); cached != nil {
		round, err := e.currentRound(ctx, incidentID)
		if err != nil {
			return nil, nil, nil, err
		}
		if !casefile.FromEarlierRound(cached.asOf, round) {
			log.Debug("缓存命中", "incident", incidentID)
			return cached.response, nil, nil, nil
		}
	}

	// 2. Rate Limit 检查
	if err := e.checkRateLimit(incidentID); err != nil {
		return nil, nil, nil, err
	}

	// 3. 查齐证据 + 构建 Prompt（超限逐档截断）
	ev, err := e.sources.AssembleIncidentContext(ctx, incidentID)
	if err != nil {
		return nil, nil, nil, err
	}
	incident, historical := ev.Incident, ev.Historical
	ev.LastRuns = e.sources.ReadLastRuns(ctx, ev)
	prompt := e.sources.BuildPromptWithTruncation(ev)
	prompt.User = e.forModel(prompt.User + e.sources.WritingLanguageLine(ctx))

	// 6. 通过 ai.AIService 调用 LLM（预算扣减在 Complete 内部处理）：用交初步看法的工具交，只写文字没交的按没做成
	box := &report.QuickLookBox{}
	completeResult, err := e.aiService.Complete(ctx, &ai.CompleteRequest{
		Role:         ai.RoleBackground,
		SystemPrompt: prompt.System,
		UserPrompt:   prompt.User,
		IncidentID:   incidentID,
		Finish:       report.NewQuickLookTool(box, casefile.InternalWordsOf(ev, prompts.QuickLookTool)),
	})
	if err != nil {
		return nil, nil, nil, fmt.Errorf("LLM 调用失败: %w", err)
	}
	look := box.Take()
	if look == nil {
		return nil, nil, nil, fmt.Errorf("%w：调用结束却没收到初步看法", ai.ErrNoReport)
	}
	result := &SummarizeResponse{IncidentID: incidentID, QuickLook: look, SimilarIncidents: casefile.BuildSimilarMatches(historical), GeneratedAt: time.Now().UnixMilli()}

	result.AsOf = ev.ReadAt.UTC().Format(time.RFC3339)

	// 8. 更新 rate limit
	e.recordCall(incidentID)

	// 9. 缓存（已完结事件）
	if cacheableStates[incident.State] {
		e.setCache(incidentID, result, ev.ReadAt)
	}

	return result, ev, completeResult, nil
}

// ==================== Prompt 构建 ====================

// ==================== 报告持久化 ====================

// reportToSummarizeResponse 存下的那一份 → 响应
func reportToSummarizeResponse(r *database.AIReport) (*SummarizeResponse, error) {
	resp := &SummarizeResponse{
		IncidentID:       r.IncidentID,
		SimilarIncidents: []casefile.SimilarMatch{},
		GeneratedAt:      r.CreatedAt.UnixMilli(),
		AsOf:             r.AsOf().UTC().Format(time.RFC3339),
		ReportID:         r.ID,
		FromCache:        true,
	}
	if r.Findings != "" {
		if err := json.Unmarshal([]byte(r.Findings), &resp.QuickLook); err != nil {
			return nil, fmt.Errorf("报告 %d 的初步看法: %w", r.ID, err)
		}
	} else {
		resp.Text = strings.TrimSpace(r.RootCauseAnalysis + "\n" + r.Summary)
	}
	if r.SimilarIncidents != "" {
		if err := json.Unmarshal([]byte(r.SimilarIncidents), &resp.SimilarIncidents); err != nil {
			return nil, fmt.Errorf("报告 %d 的相似事件: %w", r.ID, err)
		}
	}
	return resp, nil
}

// saveBackgroundReport 持久化 background 分析报告
func (e *Enricher) saveBackgroundReport(ctx context.Context, ev *casefile.IncidentEvidence, result *SummarizeResponse, trigger string, cr *ai.CompleteResult) {
	if e.sources.ReportRepo == nil || ev == nil || ev.Incident == nil {
		return
	}
	incident := ev.Incident

	findingsJSON, err := json.Marshal(result.QuickLook)
	if err != nil {
		log.Warn("序列化初步看法失败，没有保存", "incident", incident.ID, "err", err)
		return
	}
	similarsJSON, err := json.Marshal(result.SimilarIncidents)
	if err != nil {
		log.Warn("序列化相似事件失败，没有保存初步看法", "incident", incident.ID, "err", err)
		return
	}

	report := &database.AIReport{
		IncidentID:        incident.ID,
		ClusterID:         incident.ClusterID,
		Role:              "background",
		Trigger:           trigger,
		RootCauseAnalysis: result.QuickLook.Likely,
		Findings:          string(findingsJSON),
		SimilarIncidents:  string(similarsJSON),
		IncidentSeverity:  incident.Severity,
		IncidentMembers:   len(ev.Entities),
		CreatedAt:         time.Now(),
	}

	if cr != nil {
		report.ProviderName = cr.ProviderName
		report.Model = cr.Model
		report.InputTokens = cr.InputTokens
		report.OutputTokens = cr.OutputTokens
		report.DurationMs = cr.Duration.Milliseconds()
	}

	if _, err := e.createReport(ctx, report, ev); err != nil {
		log.Warn("保存 AI 报告失败", "incident", incident.ID, "err", err)
	}
}

// atlhyper_master_v2/aiops/enricher/budget_skip.go
// 自动调查在调用前因额度用完（且没有可用的备用提供商）而不调用（后台分析的额度，或深度分析的额度：深度分析不论后台分析做没做成都照自己的规则判断）：事件时间线记一条
// investigation_skipped（reason = budget，带用完的是哪一项）。同一起事件、同一个用途只记一次；记过的重启后算已定，
// 额度恢复后要查由人点。人点的调查不经这里（因额度失败记 investigation_failed）
package enricher

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"AtlHyper/atlhyper_master_v2/ai"
	"AtlHyper/atlhyper_master_v2/ai/budget"
	"AtlHyper/atlhyper_master_v2/aiops"
)

// autoCallable 自动调查调用之前定这次能不能调：与人点的调查调用时同一处判断（ai.AIService.RouteRole，含额度用完换备用提供商）。
// 额度用完而备用可用 → 照常查（用备用）；额度用完且没有可用的备用 → 时间线记一条额度用完（写的是这个用途挡住的那一项）、不调用；
// 没分配提供商 → 照常往下走（调用时失败，按「AI 没配」只提示、不记）；别的读不出 → 这次不调用、只留日志
func (e *Enricher) autoCallable(ctx context.Context, incidentID, role string) bool {
	ctx, cancel := context.WithTimeout(ctx, recordTimeout)
	defer cancel()
	route, err := e.aiService.RouteRole(ctx, role)
	var exhausted *ai.BudgetExhaustedError
	switch {
	case err == nil:
		if route != nil && route.Fallback {
			log.Info("额度用完，自动调查用备用提供商", "incident", incidentID, "role", role, "provider", route.ProviderName)
		}
		return true
	case errors.As(err, &exhausted):
		log.Warn("额度用完且没有可用的备用提供商，跳过自动调查", "incident", incidentID, "role", role)
		e.skipBudget(ctx, incidentID, &exhausted.Exhaustion)
		return false
	case errors.Is(err, ai.ErrRoleNotAssigned):
		return true
	default:
		log.Warn("读不出这个用途现在能不能调用，本次跳过自动调查", "incident", incidentID, "role", role, "err", err)
		return false
	}
}

// skipBudget 额度用完、这次自动调查不调用：时间线记一条（这起事件这个用途已记过就不再记）。读时间线失败时照记（多一条比漏掉原因好）
func (e *Enricher) skipBudget(ctx context.Context, incidentID string, exhausted *budget.Exhaustion) {
	if exhausted == nil {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, recordTimeout)
	defer cancel()
	skips, err := e.budgetSkipsOf(ctx, incidentID)
	if err != nil {
		log.Warn("读这起事件记过的额度用完失败，照记一条", "incident", incidentID, "err", err)
	}
	for _, s := range skips {
		if s.Budget.Role == exhausted.Role {
			return
		}
	}
	e.recordSkip(ctx, incidentID, time.Now(), aiops.InvestigationSkip{Reason: aiops.InvestigationSkipBudget, Budget: exhausted})
}

// LatestBudgetSkip 这起事件最近一次因深度分析的额度用完没有自动调查（时间线里记下的）；没有为 nil。
// 后台分析（摘要）的额度用完不算：深度分析不论摘要做没做成都照自己的规则判断，摘要没做成不是没调查的原因
func (e *Enricher) LatestBudgetSkip(ctx context.Context, incidentID string) (*aiops.InvestigationSkip, error) {
	skips, err := e.budgetSkipsOf(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	for i := len(skips) - 1; i >= 0; i-- {
		if skips[i].Budget.Role == ai.RoleAnalysis {
			return &skips[i], nil
		}
	}
	return nil, nil
}

// budgetSkipsOf 时间线里记下的额度用完（按时间先后；读不出来的那一条跳过：它在时间线上按原文显示）
func (e *Enricher) budgetSkipsOf(ctx context.Context, incidentID string) ([]aiops.InvestigationSkip, error) {
	rows, err := e.incidentRepo.GetTimeline(ctx, incidentID)
	if err != nil {
		return nil, err
	}
	var out []aiops.InvestigationSkip
	for _, row := range rows {
		if row.EventType != aiops.TimelineInvestigationSkipped {
			continue
		}
		var s aiops.InvestigationSkip
		if err := json.Unmarshal([]byte(row.Detail), &s); err != nil || s.Reason != aiops.InvestigationSkipBudget || s.Budget == nil {
			continue
		}
		out = append(out, s)
	}
	return out, nil
}

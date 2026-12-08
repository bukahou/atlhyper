// atlhyper_master_v2/aiops/enricher/budget_skip.go
// 自动调查在调用前因额度用完而不调用（后台分析的额度，或后台分析做完后深度分析的额度）：事件时间线记一条
// investigation_skipped（reason = budget，带用完的是哪一项）。同一起事件、同一个用途只记一次；记过的重启后算已定，
// 额度恢复后要查由人点。人点的调查不经这里（因额度失败记 investigation_failed）
package enricher

import (
	"context"
	"encoding/json"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/budget"
	"AtlHyper/atlhyper_master_v2/aiops"
)

// skipBudget 额度用完、这次自动调查不调用：时间线记一条（这起事件这个用途已记过就不再记）。读时间线失败时照记（多一条比漏掉原因好）
func (e *Enricher) skipBudget(incidentID string, exhausted *budget.Exhaustion) {
	if exhausted == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), recordTimeout)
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

// LatestBudgetSkip 这起事件最近一次因额度用完没有自动调查（时间线里记下的）；没有为 nil
func (e *Enricher) LatestBudgetSkip(ctx context.Context, incidentID string) (*aiops.InvestigationSkip, error) {
	skips, err := e.budgetSkipsOf(ctx, incidentID)
	if err != nil || len(skips) == 0 {
		return nil, err
	}
	return &skips[len(skips)-1], nil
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

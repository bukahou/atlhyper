package enricher

import (
	"context"
	"encoding/json"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
)

// skipExpected 计划内的中断不自动调查：时间线记一条（同一起只记一条），返回真。转成正常故障后另有一次触发，照平时的规则
func (bt *backgroundTrigger) skipExpected(evt triggerEvent, now time.Time) bool {
	if !evt.Expected {
		return false
	}
	log.Info("计划内的中断，不自动调查", "incident", evt.IncidentID)
	if bt.noteSkipOnce(evt.IncidentID, aiops.InvestigationSkipExpected, now) {
		ctx, cancel := context.WithTimeout(bt.lifetime(), 10*time.Second)
		defer cancel()
		bt.enricher.recordSkip(ctx, evt.IncidentID, time.Now(), aiops.InvestigationSkip{Reason: aiops.InvestigationSkipExpected})
	}
	return true
}

// isExpectedRow 库里这一起现在是计划内的中断
func isExpectedRow(inc *database.AIOpsIncident) bool {
	return inc.ExpectedKind != "" && inc.ExpectedOverdueAt == nil
}

// decidesAuto 「没有自动调查」那一条说明自动调查已经定下来了；因为是计划内而没查的不算：转成正常故障后还要按平时的规则定一次
func decidesAuto(row *database.AIOpsIncidentTimeline) bool {
	if row.EventType != aiops.TimelineInvestigationSkipped {
		return false
	}
	var skip aiops.InvestigationSkip
	return json.Unmarshal([]byte(row.Detail), &skip) != nil || skip.Reason != aiops.InvestigationSkipExpected
}

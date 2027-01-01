package investigation

import (
	"context"
	"encoding/json"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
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

// withoutExpected 去掉计划内的中断：给模型看的「这个对象以前出过的事件」不含它们，否则次数会把发布也算成故障
func withoutExpected(list []*database.AIOpsIncident) []*database.AIOpsIncident {
	return slices.DeleteFunc(slices.Clone(list), (*database.AIOpsIncident).IsExpected)
}

// decidesAuto 「没有自动调查」那一条说明自动调查已经定下来了；因为是计划内而没查的不算：转成正常故障后还要按平时的规则定一次
func decidesAuto(row *database.AIOpsIncidentTimeline) bool {
	if row.EventType != aiops.TimelineInvestigationSkipped {
		return false
	}
	var skip aiops.InvestigationSkip
	return json.Unmarshal([]byte(row.Detail), &skip) != nil || skip.Reason != aiops.InvestigationSkipExpected
}

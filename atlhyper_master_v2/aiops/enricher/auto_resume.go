// atlhyper_master_v2/aiops/enricher/auto_resume.go
// 重启后接着定重启前还没定下来的自动调查：等待（同一时刻开立的同类、代表等窗口结束）、排队与查到一半的只在内存里，
// 重启就没了。「定下来了」从库里推：有自动调查的报告，或时间线记过「没有自动调查」「自动调查没有完成」
package enricher

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
)

// resumeLookback 接着定多久之内开立的：最长的等待是一个归组窗口（2 分钟），再留出重启本身要的时间
const resumeLookback = 15 * time.Minute

// ResumeAutoInvestigations 启动时接着定重启前没定下来的自动调查（须在引擎从库里放回组之后调用）。
// 只看检测与告警条件开的（会等归组的那几种）、近 resumeLookback 之内开立的事件；已有自动调查的报告、
// 或时间线记过「没有自动调查」的不再动。组里不是代表的直接记一条 grouped（不调模型）；其余的交回队列，
// 照原来的规则定（代表等到窗口结束，已过了就马上查；之后的上限、预算照常）
func (e *Enricher) ResumeAutoInvestigations(ctx context.Context) {
	if e.bgTrigger == nil {
		return
	}
	since := time.Now().Add(-resumeLookback)
	rows, err := e.incidentRepo.ListForCoGroups(ctx, since)
	if err != nil {
		log.Warn("读重启前开立的事件失败，重启前没定下来的自动调查不接着定", "err", err)
		return
	}
	resumed, grouped := 0, 0
	for _, inc := range rows {
		if !holdsForCoGroup(inc) || inc.CreatedAt.Before(since) {
			continue
		}
		decided, err := e.autoDecided(ctx, inc.ID)
		if err != nil {
			log.Warn("读这起事件的自动调查记录失败，不接着定", "incident", inc.ID, "err", err)
			continue
		}
		if decided {
			continue
		}
		if inc.CoGroupID != "" && inc.CoGroupID != inc.ID {
			e.skipGrouped(ctx, inc.ID, inc.CoGroupID)
			grouped++
			continue
		}
		if e.bgTrigger.Submit(triggerEvent{IncidentID: inc.ID, Severity: inc.Severity, Trigger: TriggerIncidentCreated, Recurrence: inc.Recurrence}) != nil {
			continue // 已停止或队列满（Submit 留痕）
		}
		resumed++
	}
	if resumed+grouped > 0 {
		log.Info("接着定重启前没定下来的自动调查", "resumed", resumed, "grouped", grouped)
	}
}

// holdsForCoGroup 这起事件的自动调查会不会先等归组：检测与告警条件开的才会（系统自己发现的不归组）
func holdsForCoGroup(inc *database.AIOpsIncident) bool {
	return inc.Source == database.IncidentSourceDetector || inc.Source == database.IncidentSourceCondition
}

// autoDecided 这起事件的自动调查定下来了没有：有自动调查的报告，或时间线记过「没有自动调查」或「自动调查没有完成」。
// 重启前被打断、没来得及记失败的不算已定（再试一次）
func (e *Enricher) autoDecided(ctx context.Context, incidentID string) (bool, error) {
	if e.reportRepo != nil {
		reports, err := e.reportRepo.ListByIncident(ctx, incidentID)
		if err != nil {
			return false, err
		}
		if len(autoRunsOf(reports)) > 0 {
			return true, nil
		}
	}
	timeline, err := e.incidentRepo.GetTimeline(ctx, incidentID)
	if err != nil {
		return false, err
	}
	for _, row := range timeline {
		if row.EventType == aiops.TimelineInvestigationSkipped {
			return true, nil
		}
		// 自动调查没查完、已记下（重试会反复撞上限、反复花钱；人可以点重新调查）。人点的没查完不算自动调查已定
		if row.EventType == aiops.TimelineInvestigationFailed {
			if f, err := aiops.ParseInvestigationFailed(row.Detail); err == nil && f.Auto {
				return true, nil
			}
		}
	}
	return false, nil
}

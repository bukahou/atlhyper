// 一起出问题的一组（detect/aiops/cogroup）：只自动调查代表那一起，其余的在时间线记一条为什么没查、调查见哪一起；
// 代表的调查上下文写明这一组，让它找共同的原因（casefile/cogroup_context.go）。人点的调查不经这里
package investigation

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// CoGroupHolds 归组规则给的结果（aiops.Engine 满足）
type CoGroupHolds interface {
	CoGroupHold(incidentID string) aiops.CoGroupHold
}

// SetCoGroups 接上归组规则：一组只自动调查代表那一起
func (e *Enricher) SetCoGroups(h CoGroupHolds) { e.coGroups = h }

// coGroupGate 这次自动调查：要先等多久（还说不准会不会归组、代表等窗口结束；0 = 不用等），
// 以及它是不是组里不是代表的那几起（返回组编号，调用方不查并记一条；其余为空串）。
// 同一次发布的组里，代表已经不在进行、或这一起比代表更重时，这一起单独查（见 releaseMemberAlone）
func (e *Enricher) coGroupGate(evt triggerEvent) (time.Duration, string) {
	if e.coGroups == nil {
		return 0, ""
	}
	h := e.coGroups.CoGroupHold(evt.IncidentID)
	if h.GroupID != "" && !h.Representative {
		if h.Kind == model.CoGroupKindRelease && e.releaseMemberAlone(evt, h.GroupID) || casefile.OneCauseKinds[h.Kind] && e.representativeEnded(h.GroupID) {
			return 0, ""
		}
		return 0, h.GroupID
	}
	if wait := time.Until(h.Until); !h.Until.IsZero() && wait > 0 {
		return wait, ""
	}
	return 0, ""
}

// releaseMemberAlone 同一次发布的组里不是代表的这一起要不要单独自动调查：代表已经不在进行（恢复观察或已关闭），
// 或这一起这次触发时的严重度比代表的峰值更高。读不到代表时照组里的规则不查（只留日志）
func (e *Enricher) releaseMemberAlone(evt triggerEvent, groupID string) bool {
	ctx, cancel := context.WithTimeout(e.lifetime(), 10*time.Second)
	defer cancel()
	rep, err := e.sources.IncidentRepo.GetByID(ctx, groupID)
	if err != nil || rep == nil {
		log.Warn("读同一次发布的代表失败，这一起照组里的规则不自动调查", "incident", evt.IncidentID, "group", groupID, "err", err)
		return false
	}
	ended := rep.State != string(aiops.StateWarning) && rep.State != string(aiops.StateIncident)
	heavier := cogroup.ReleaseMemberHeavier(evt.Severity, rep.Severity)
	if ended || heavier {
		log.Info("同一次发布的组员单独自动调查", "incident", evt.IncidentID, "group", groupID, "representativeEnded", ended, "heavier", heavier)
		return true
	}
	return false
}

// representativeEnded 代表已经好了、这一起却又出了新的变化：它没跟着好，单独查。读不到代表时照组里的规则不查（只留日志）
func (e *Enricher) representativeEnded(groupID string) bool {
	ctx, cancel := context.WithTimeout(e.lifetime(), 10*time.Second)
	defer cancel()
	rep, err := e.sources.IncidentRepo.GetByID(ctx, groupID)
	if err != nil || rep == nil {
		log.Warn("读这一件的代表失败，照组里的规则不自动调查", "group", groupID, "err", err)
		return false
	}
	return !incident.StillOpen(rep)
}

// skipGrouped 组里不是代表的这一起不自动调查：时间线记一条（调查在代表那一起、组里几起）。读不到组里几起时只少写这个数
func (e *Enricher) skipGrouped(ctx context.Context, incidentID, groupID string) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	size, kind := 0, ""
	if rows, err := e.sources.IncidentRepo.ListCoGroup(ctx, groupID); err != nil {
		log.Warn("读同时发生的一组失败，时间线不写组里几起", "incident", incidentID, "group", groupID, "err", err)
	} else {
		size = len(rows)
		kind, _ = incident.CoGroupKindOf(rows)
	}
	log.Info("一组只自动调查代表那一起，这一起不查", "incident", incidentID, "group", groupID, "size", size, "kind", kind)
	e.recordSkip(ctx, incidentID, time.Now(), aiops.InvestigationSkip{Reason: aiops.InvestigationSkipGrouped, GroupIncidentID: groupID, GroupSize: size, GroupKind: kind})
}

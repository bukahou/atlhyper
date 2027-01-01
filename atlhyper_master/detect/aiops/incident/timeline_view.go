// 事件详情页时间线的展示形态：状态与严重度的变化逐条转成结构化记录，检测记录合并成最后一条。
//
// 全部是纯函数：输入库里的记录，输出给前端的结构化数据。文字由前端按 i18n 渲染，这里只给码与数值
package incident

import (
	"encoding/json"
	"slices"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// TimelineReasonSubjectDeleted 时间线展示记录的原因码：主体的对象已被删除
const TimelineReasonSubjectDeleted = "subject_deleted"

// TimelineReasonUnreadable 时间线展示记录的原因码：结构化的记录在库里读不出来（只给这个码，⛔ 不给原文）
const TimelineReasonUnreadable = "unreadable"

// BuildTimelineView 时间线的展示形态：状态与严重度的变化逐条转成结构化记录，检测记录合并成最后一条
func BuildTimelineView(timeline []*aiops.IncidentTimeline) []aiops.IncidentTimelineItem {
	items := []aiops.IncidentTimelineItem{}
	var anomaly *aiops.IncidentTimelineItem
	for _, t := range timeline {
		if t.EventType == aiops.TimelineAnomalyDetected {
			if anomaly == nil {
				first := t.Timestamp
				anomaly = &aiops.IncidentTimelineItem{At: t.Timestamp, Kind: aiops.TimelineItemAnomaly, FirstAt: &first}
			}
			last := t.Timestamp
			anomaly.Count++
			anomaly.LastAt = &last
			continue
		}
		items = append(items, timelineItem(t))
	}
	if anomaly != nil {
		items = append(items, *anomaly)
	}
	return items
}

// TimelineItemOf 库里的一条时间线 → 展示记录（与 BuildTimelineView 同一套读法；检测记录不合并，原文在 Detail）
func TimelineItemOf(row *database.AIOpsIncidentTimeline) aiops.IncidentTimelineItem {
	return timelineItem(toAIOpsTimeline([]*database.AIOpsIncidentTimeline{row})[0])
}

func timelineItem(t *aiops.IncidentTimeline) aiops.IncidentTimelineItem {
	item := aiops.IncidentTimelineItem{At: t.Timestamp}
	switch {
	case slices.Contains(stateChangeTypes, t.EventType):
		readStateChange(&item, t)
	case t.EventType == aiops.TimelineRiskCleared:
		item.Kind = aiops.TimelineItemRiskCleared
	case t.EventType == aiops.TimelineConditionMatched:
		var d aiops.ConditionMatchDetail
		if err := json.Unmarshal([]byte(t.Detail), &d); err != nil {
			unreadable(&item)
			break
		}
		item.Kind, item.Condition, item.Severity = aiops.TimelineItemConditionMatched, d.Condition, d.Severity
		if d.DetectorKey != "" {
			item.Detector = &aiops.IncidentDetector{Key: d.DetectorKey, Target: d.Target}
		}
	case slices.Contains(aiops.TimelinePlanKinds, t.EventType):
		var d aiops.PlanStepDetail
		if err := json.Unmarshal([]byte(t.Detail), &d); err != nil {
			unreadable(&item)
			break
		}
		item.Kind, item.Actor, item.Note = t.EventType, d.Actor, d.Note
		ns, _, name := aiops.SplitEntityKey(t.EntityKey)
		item.Plan = &aiops.IncidentTimelinePlan{ID: d.PlanID, Change: d.Change, Namespace: ns, Name: name, Code: d.Code, TakenOver: d.TakenOver, Execution: d.Execution,
			Auto: (t.EventType == aiops.TimelinePlanApproved || t.EventType == aiops.TimelinePlanWithdrawn) && d.Actor == model.PlanActorSystem, Gaps: d.Gaps}
		if item.Plan.Gaps == nil {
			item.Plan.Gaps = []aiops.PlanNeedGap{}
		}
		if item.Plan.Auto {
			item.Actor = "" // 不是人批准的：不当操作人
		}
	case t.EventType == aiops.TimelineFollowedBy:
		var d aiops.FollowedByDetail
		if err := json.Unmarshal([]byte(t.Detail), &d); err != nil {
			unreadable(&item)
			break
		}
		item.Kind, item.FollowedBy = aiops.TimelineItemFollowedBy, &d
	case t.EventType == aiops.TimelineExpectedOverdue:
		var d aiops.ExpectedOverdueDetail
		if err := json.Unmarshal([]byte(t.Detail), &d); err != nil {
			unreadable(&item)
			break
		}
		item.Kind, item.Expected = aiops.TimelineItemExpectedOverdue, &d
	case t.EventType == aiops.TimelineNewUsual || t.EventType == aiops.TimelineNewUsualUndone:
		var d aiops.NewUsualDetail
		if err := json.Unmarshal([]byte(t.Detail), &d); err != nil {
			unreadable(&item)
			break
		}
		item.Kind, item.Actor, item.NewUsual = t.EventType, d.Actor, d.Items
	case t.EventType == aiops.TimelineInvestigationSkipped:
		var d aiops.InvestigationSkip
		if err := json.Unmarshal([]byte(t.Detail), &d); err != nil {
			unreadable(&item)
			break
		}
		item.Kind, item.Skip = aiops.TimelineItemInvestigationSkipped, &d
	case t.EventType == aiops.TimelineSeverityCapped:
		var d aiops.SeverityCap
		if err := json.Unmarshal([]byte(t.Detail), &d); err != nil {
			unreadable(&item)
			break
		}
		item.Kind, item.Severity, item.Cap = aiops.TimelineItemSeverityCapped, d.Ceiling, &d
	case t.EventType == aiops.TimelineInvestigationFailed:
		d, err := aiops.ParseInvestigationFailed(t.Detail)
		if err != nil {
			unreadable(&item)
			break
		}
		// 谁点的、补充说明放进 Actor / Note：与认领转交按同一个权限裁
		item.Kind, item.Failure, item.Actor, item.Note = aiops.TimelineItemInvestigationFailed, &d.InvestigationFailure, d.RequestedBy, d.Note
	case t.EventType == aiops.TimelineClaimed || t.EventType == aiops.TimelineHandedOff || t.EventType == aiops.TimelineReleased:
		var d aiops.OwnerChangeDetail
		if err := json.Unmarshal([]byte(t.Detail), &d); err != nil {
			unreadable(&item)
			break
		}
		item.Kind, item.Actor, item.Target, item.Note = ownerKinds[t.EventType], d.Actor, d.To, d.Note
		if t.EventType == aiops.TimelineClaimed && d.Accepted {
			item.Kind = aiops.TimelineItemAccepted
		}
	default:
		item.Kind, item.Detail = aiops.TimelineItemNote, t.Detail
	}
	return item
}

// unreadable 结构化的记录读不出来：展示成「记录」并只给原因码，⛔ 不放原文——原文可能带人名与留言，
// 按权限裁剪展示记录时只清人名、留言那几个字段（aiops.IncidentDetail.WithoutOperators），原文放进 Detail 会绕过裁剪
func unreadable(item *aiops.IncidentTimelineItem) {
	item.Kind, item.Reason = aiops.TimelineItemNote, TimelineReasonUnreadable
}

var ownerKinds = map[string]string{
	aiops.TimelineClaimed:   aiops.TimelineItemClaimed,
	aiops.TimelineHandedOff: aiops.TimelineItemHandedOff,
	aiops.TimelineReleased:  aiops.TimelineItemReleased,
}

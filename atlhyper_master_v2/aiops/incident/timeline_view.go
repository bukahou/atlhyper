// atlhyper_master_v2/aiops/incident/timeline_view.go
// 事件详情页时间线的展示形态：状态与严重度的变化逐条转成结构化记录，检测记录合并成最后一条。
//
// 全部是纯函数：输入库里的记录，输出给前端的结构化数据。文字由前端按 i18n 渲染，这里只给码与数值
package incident

import (
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// subjectGoneNote 对象删除引起的恢复观察，在时间线原文里的标记（写与读都用它）
const subjectGoneNote = "对象已删除"

// TimelineReasonSubjectDeleted 时间线展示记录的原因码：主体的对象已被删除
const TimelineReasonSubjectDeleted = "subject_deleted"

// TimelineReasonUnreadable 时间线展示记录的原因码：结构化的记录在库里读不出来（只给这个码，⛔ 不给原文）
const TimelineReasonUnreadable = "unreadable"

var timelineRisk = regexp.MustCompile(`风险 (\d+)\)`)
var raisedSeverity = regexp.MustCompile(`严重度升高 → (\w+)`)

// BuildTimelineView 时间线的展示形态：状态与严重度的变化逐条转成结构化记录，检测记录合并成最后一条。
// 原文由本包的 transition.go 按固定格式写出，这里按同一格式读回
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
	item := aiops.IncidentTimelineItem{At: t.Timestamp, Risk: parseTimelineRisk(t.Detail)}
	switch {
	case t.EventType == aiops.TimelineSeverityRaised:
		item.Kind = aiops.TimelineItemSeverityRaised
		if match := raisedSeverity.FindStringSubmatch(t.Detail); match != nil {
			item.Severity = match[1]
		}
	case t.EventType == aiops.TimelineRecoveryStarted || (t.EventType == aiops.TimelineStateChange && strings.HasPrefix(t.Detail, legacyRecoveryPrefix)):
		// 不带风险数：记下的是进入恢复观察前最后一次的值（常是峰值），与「回落」对不上
		item.Kind, item.Risk = aiops.TimelineItemRecoveryStarted, nil
		if strings.Contains(t.Detail, subjectGoneNote) {
			item.Reason = TimelineReasonSubjectDeleted
		}
	case t.EventType == aiops.TimelineRiskCleared:
		item.Kind, item.Risk = aiops.TimelineItemRiskCleared, nil
	case t.EventType == aiops.TimelineRecurrence:
		item.Kind = aiops.TimelineItemRecurred
	case t.EventType == aiops.TimelineConditionMatched:
		var d aiops.ConditionMatchDetail
		if err := json.Unmarshal([]byte(t.Detail), &d); err != nil {
			unreadable(&item)
			break
		}
		item.Kind, item.Risk, item.Condition, item.Severity = aiops.TimelineItemConditionMatched, nil, d.Condition, d.Severity
		if d.DetectorKey != "" {
			item.Detector = &aiops.IncidentDetector{Key: d.DetectorKey, Target: d.Target}
		}
	case slices.Contains(aiops.TimelinePlanKinds, t.EventType):
		var d aiops.PlanStepDetail
		if err := json.Unmarshal([]byte(t.Detail), &d); err != nil {
			unreadable(&item)
			break
		}
		item.Kind, item.Risk, item.Actor, item.Note = t.EventType, nil, d.Actor, d.Note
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
		item.Kind, item.Risk, item.FollowedBy = aiops.TimelineItemFollowedBy, nil, &d
	case t.EventType == aiops.TimelineExpectedOverdue:
		var d aiops.ExpectedOverdueDetail
		if err := json.Unmarshal([]byte(t.Detail), &d); err != nil {
			unreadable(&item)
			break
		}
		item.Kind, item.Risk, item.Expected = aiops.TimelineItemExpectedOverdue, nil, &d
	case t.EventType == aiops.TimelineNewUsual || t.EventType == aiops.TimelineNewUsualUndone:
		var d aiops.NewUsualDetail
		if err := json.Unmarshal([]byte(t.Detail), &d); err != nil {
			unreadable(&item)
			break
		}
		item.Kind, item.Risk, item.Actor, item.NewUsual = t.EventType, nil, d.Actor, d.Items
	case t.EventType == aiops.TimelineInvestigationSkipped:
		var d aiops.InvestigationSkip
		if err := json.Unmarshal([]byte(t.Detail), &d); err != nil {
			unreadable(&item)
			break
		}
		item.Kind, item.Risk, item.Skip = aiops.TimelineItemInvestigationSkipped, nil, &d
	case t.EventType == aiops.TimelineSeverityCapped:
		var d aiops.SeverityCap
		if err := json.Unmarshal([]byte(t.Detail), &d); err != nil {
			unreadable(&item)
			break
		}
		item.Kind, item.Risk, item.Severity, item.Cap = aiops.TimelineItemSeverityCapped, nil, d.Ceiling, &d
	case t.EventType == aiops.TimelineInvestigationFailed:
		d, err := aiops.ParseInvestigationFailed(t.Detail)
		if err != nil {
			unreadable(&item)
			break
		}
		// 谁点的、补充说明放进 Actor / Note：与认领转交按同一个权限裁
		item.Kind, item.Risk, item.Failure, item.Actor, item.Note = aiops.TimelineItemInvestigationFailed, nil, &d.InvestigationFailure, d.RequestedBy, d.Note
	case t.EventType == aiops.TimelineClaimed || t.EventType == aiops.TimelineHandedOff || t.EventType == aiops.TimelineReleased:
		var d aiops.OwnerChangeDetail
		if err := json.Unmarshal([]byte(t.Detail), &d); err != nil {
			unreadable(&item)
			break
		}
		item.Kind, item.Risk, item.Actor, item.Target, item.Note = ownerKinds[t.EventType], nil, d.Actor, d.To, d.Note
		if t.EventType == aiops.TimelineClaimed && d.Accepted {
			item.Kind = aiops.TimelineItemAccepted
		}
	case t.EventType == aiops.TimelineStateChange && strings.Contains(t.Detail, "healthy → warning"):
		item.Kind = aiops.TimelineItemCreated
	case t.EventType == aiops.TimelineStateChange && strings.Contains(t.Detail, "→ "+string(aiops.StateIncident)):
		item.Kind = aiops.TimelineItemEscalated
	case t.EventType == aiops.TimelineStateChange && strings.Contains(t.Detail, "没有数据"):
		item.Kind = aiops.TimelineItemClosedStale
	case t.EventType == aiops.TimelineStateChange && strings.HasPrefix(t.Detail, "事件已关闭"):
		item.Kind = aiops.TimelineItemClosed
	default:
		item.Kind, item.Detail, item.Risk = aiops.TimelineItemNote, t.Detail, nil
	}
	return item
}

// unreadable 结构化的记录读不出来：展示成「记录」并只给原因码，⛔ 不放原文——原文可能带人名与留言，
// 按权限裁剪展示记录时只清人名、留言那几个字段（aiops.IncidentDetail.WithoutOperators），原文放进 Detail 会绕过裁剪
func unreadable(item *aiops.IncidentTimelineItem) {
	item.Kind, item.Detail, item.Risk, item.Reason = aiops.TimelineItemNote, "", nil, TimelineReasonUnreadable
}

var ownerKinds = map[string]string{
	aiops.TimelineClaimed:   aiops.TimelineItemClaimed,
	aiops.TimelineHandedOff: aiops.TimelineItemHandedOff,
	aiops.TimelineReleased:  aiops.TimelineItemReleased,
}

func parseTimelineRisk(detail string) *int {
	match := timelineRisk.FindStringSubmatch(detail)
	if match == nil {
		return nil
	}
	risk, err := strconv.Atoi(match[1])
	if err != nil {
		return nil
	}
	return &risk
}

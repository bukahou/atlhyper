// timeline_state.go 时间线里状态、严重度变化那几类的写与读。内容是 aiops.StateChangeDetail 的 JSON；老记录是一句话，照当时的写法认
package incident

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// stateChangeTypes 内容是 StateChangeDetail 的几类
var stateChangeTypes = []string{aiops.TimelineStateChange, aiops.TimelineSeverityRaised, aiops.TimelineRecoveryStarted, aiops.TimelineRecurrence}

// stateChangeDetail 写进时间线的内容
func stateChangeDetail(d aiops.StateChangeDetail) string {
	raw, _ := json.Marshal(d) // 都是字符串与整数，编码不会失败
	return string(raw)
}

// readStateChange 读回一条状态、严重度变化，填进展示记录
func readStateChange(item *aiops.IncidentTimelineItem, t *aiops.IncidentTimeline) {
	var d aiops.StateChangeDetail
	if strings.HasPrefix(t.Detail, "{") {
		if err := json.Unmarshal([]byte(t.Detail), &d); err != nil {
			unreadable(item)
			return
		}
	} else {
		d = oldStateChange(t.Detail)
	}
	item.Risk = d.Risk
	switch {
	case t.EventType == aiops.TimelineSeverityRaised:
		item.Kind, item.Severity = aiops.TimelineItemSeverityRaised, d.Severity
	case t.EventType == aiops.TimelineRecurrence:
		item.Kind = aiops.TimelineItemRecurred
	case t.EventType == aiops.TimelineRecoveryStarted || d.To == aiops.StateRecovery:
		// 不带风险数：记下的是进入恢复观察前最后一次的值（常是峰值），与「回落」对不上
		item.Kind, item.Risk, item.Reason = aiops.TimelineItemRecoveryStarted, nil, d.Reason
	case d.To == aiops.StateWarning:
		item.Kind = aiops.TimelineItemCreated
	case d.To == aiops.StateIncident:
		item.Kind = aiops.TimelineItemEscalated
	case d.To == aiops.StateStable && aiops.ClosedLost(d.Reason):
		item.Kind = aiops.TimelineItemClosedStale
	case d.To == aiops.StateStable:
		item.Kind = aiops.TimelineItemClosed
	default:
		item.Kind, item.Detail, item.Risk = aiops.TimelineItemNote, t.Detail, nil
	}
}

var (
	oldRisk     = regexp.MustCompile(`风险 (\d+)\)`)
	oldSeverity = regexp.MustCompile(`严重度升高 → (\w+)`)
)

// oldStateChange 老记录里的那句话 → 内容；认不出变成哪个状态的 To 为空串
func oldStateChange(detail string) aiops.StateChangeDetail {
	var d aiops.StateChangeDetail
	if match := oldRisk.FindStringSubmatch(detail); match != nil {
		if risk, err := strconv.Atoi(match[1]); err == nil {
			d.Risk = &risk
		}
	}
	if match := oldSeverity.FindStringSubmatch(detail); match != nil {
		d.Severity = match[1]
	}
	if strings.Contains(detail, "对象已删除") {
		d.Reason = TimelineReasonSubjectDeleted
	}
	switch {
	case strings.HasPrefix(detail, legacyRecoveryPrefix):
		d.To = aiops.StateRecovery
	case strings.Contains(detail, "healthy → warning"):
		d.To = aiops.StateWarning
	case strings.Contains(detail, "→ "+string(aiops.StateIncident)):
		d.To = aiops.StateIncident
	case strings.Contains(detail, "没有数据"):
		d.To, d.Reason = aiops.StateStable, aiops.CloseReasonStale
	case strings.HasPrefix(detail, "事件已关闭"):
		d.To, d.Reason = aiops.StateStable, aiops.CloseReasonRecovered
	}
	return d
}

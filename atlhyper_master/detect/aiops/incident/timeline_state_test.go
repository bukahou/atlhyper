package incident

import (
	"reflect"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// 状态、严重度变化那几类：库里存的是结构化的内容；读出来的展示记录与老记录那句话读出来的一样
func TestTimelineStateChange_SameAsOldSentence(t *testing.T) {
	change := func(kind aiops.TransitionKind, edit func(*aiops.IncidentTransition)) aiops.IncidentTransition {
		tr := aiops.IncidentTransition{Kind: kind, IncidentID: "inc-1", SubjectKey: "shop/deployment/api", RootCause: "shop/pod/api-a", At: transitionEpoch,
			RFinal: 0.704, Severity: "high", ToState: aiops.StateWarning}
		if edit != nil {
			edit(&tr)
		}
		return tr
	}
	for name, c := range map[string]struct {
		change aiops.IncidentTransition
		typ    string
		old    string // 老记录里的那句话
	}{
		"建事件":      {change(aiops.TransitionCreated, nil), aiops.TimelineStateChange, "状态变更: healthy → warning"},
		"升级":       {change(aiops.TransitionEscalated, nil), aiops.TimelineStateChange, "状态变更 → incident (风险 70)"},
		"严重度升高":    {change(aiops.TransitionSeverityRaised, nil), aiops.TimelineSeverityRaised, "严重度升高 → high (风险 70)"},
		"进入恢复观察":   {change(aiops.TransitionRecoveryStarted, nil), aiops.TimelineRecoveryStarted, "状态变更 → recovery (风险 70)"},
		"对象已删除":    {change(aiops.TransitionRecoveryStarted, func(tr *aiops.IncidentTransition) { tr.SubjectGone = true }), aiops.TimelineRecoveryStarted, "状态变更 → recovery (对象已删除)"},
		"复发":       {change(aiops.TransitionRecurred, nil), aiops.TimelineRecurrence, "复发 (风险 70)"},
		"观察期满关闭":   {change(aiops.TransitionClosed, nil), aiops.TimelineStateChange, "事件已关闭: 恢复观察期满"},
		"没有数据关闭":   {change(aiops.TransitionClosedStale, nil), aiops.TimelineStateChange, "事件已关闭: 主体长时间没有数据（对象已删除或 Station 断连）"},
		"风险分是零的升级": {change(aiops.TransitionEscalated, func(tr *aiops.IncidentTransition) { tr.RFinal = 0 }), aiops.TimelineStateChange, "状态变更 → incident (风险 0)"},
	} {
		t.Run(name, func(t *testing.T) {
			s, db := openSQLiteStore(t)
			if c.change.Kind != aiops.TransitionCreated {
				s.ApplyTransition(t.Context(), change(aiops.TransitionCreated, func(tr *aiops.IncidentTransition) { tr.At = transitionEpoch.Add(-time.Hour) }), nil)
			}
			if c.change.Kind == aiops.TransitionRecurred {
				s.ApplyTransition(t.Context(), change(aiops.TransitionRecoveryStarted, func(tr *aiops.IncidentTransition) { tr.At = transitionEpoch.Add(-time.Minute) }), nil)
			}
			s.ApplyTransition(t.Context(), c.change, nil)
			rows, err := db.GetTimeline(t.Context(), "inc-1")
			if err != nil || len(rows) == 0 {
				t.Fatalf("读时间线：%v，%d 条", err, len(rows))
			}
			row := rows[len(rows)-1]
			if row.EventType != c.typ || !strings.HasPrefix(row.Detail, "{") {
				t.Fatalf("存的不是结构化的内容：%s %q", row.EventType, row.Detail)
			}
			got := TimelineItemOf(row)
			want := TimelineItemOf(&database.AIOpsIncidentTimeline{IncidentID: "inc-1", Timestamp: row.Timestamp, EventType: c.typ, EntityKey: row.EntityKey, Detail: c.old})
			if !reflect.DeepEqual(got, want) || got.Kind == aiops.TimelineItemNote {
				t.Errorf("新记录读成 %+v，老记录读成 %+v", got, want)
			}
		})
	}
}

// 更早的老记录：进入恢复观察也记成 state_change；认不出的照旧当记录、原文留着
func TestTimelineStateChange_OldRows(t *testing.T) {
	seventy := 70
	for _, c := range []struct {
		typ, detail string
		want        aiops.IncidentTimelineItem
	}{
		{aiops.TimelineStateChange, "状态变更 → recovery (风险 0)", aiops.IncidentTimelineItem{Kind: aiops.TimelineItemRecoveryStarted}},
		{aiops.TimelineStateChange, "状态变更 → incident (风险 70)", aiops.IncidentTimelineItem{Kind: aiops.TimelineItemEscalated, Risk: &seventy}},
		{aiops.TimelineRecurrence, "复发", aiops.IncidentTimelineItem{Kind: aiops.TimelineItemRecurred}},
		{aiops.TimelineStateChange, "别的话 (风险 70)", aiops.IncidentTimelineItem{Kind: aiops.TimelineItemNote, Detail: "别的话 (风险 70)"}},
		{aiops.TimelineStateChange, `{"to":`, aiops.IncidentTimelineItem{Kind: aiops.TimelineItemNote, Reason: TimelineReasonUnreadable}},
	} {
		if got := TimelineItemOf(&database.AIOpsIncidentTimeline{EventType: c.typ, Detail: c.detail}); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s %q 读成 %+v，应为 %+v", c.typ, c.detail, got, c.want)
		}
	}
}

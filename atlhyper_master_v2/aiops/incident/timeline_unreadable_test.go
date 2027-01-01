package incident

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 结构化的时间线记录在库里坏了（JSON 读不出）：展示记录只给固定的原因码，⛔ 不把原文放进 detail——原文可能带人名、留言，
// 而展示记录按权限裁剪时只清人名、留言那几个字段，原文会绕过裁剪。库里的原始记录不改（按原有规则裁：认领类清空，调查没完成的整条清空）
func TestTimelineView_UnreadableRecordHidesRawText(t *testing.T) {
	const marker = "operator-a 的留言"
	at := time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC)
	kinds := append([]string{
		aiops.TimelineConditionMatched, aiops.TimelineFollowedBy, aiops.TimelineInvestigationSkipped, aiops.TimelineSeverityCapped,
		aiops.TimelineInvestigationFailed, aiops.TimelineClaimed, aiops.TimelineHandedOff, aiops.TimelineReleased,
	}, aiops.TimelinePlanKinds...)
	for _, kind := range kinds {
		t.Run(kind, func(t *testing.T) {
			raw := `{"actor":"` + marker + `","note":"` + marker // 截断的 JSON
			rows := []*aiops.IncidentTimeline{{Timestamp: at, EventType: kind, Detail: raw}}
			view := BuildTimelineView(rows)
			if len(view) != 1 {
				t.Fatalf("展示记录：%+v", view)
			}
			item := view[0]
			if item.Kind != aiops.TimelineItemNote || item.Reason != TimelineReasonUnreadable || item.Detail != "" || item.Risk != nil {
				t.Errorf("读不出的记录：%+v", item)
			}
			for name, detail := range map[string]*aiops.IncidentDetail{
				"全量":     {Timeline: rows, TimelineView: view},
				"去掉操作人":  (&aiops.IncidentDetail{Timeline: rows, TimelineView: view}).WithoutOperators(),
				"去掉调查内容": (&aiops.IncidentDetail{Timeline: rows, TimelineView: view}).WithoutInvestigationText(),
			} {
				out, err := json.Marshal(detail.TimelineView)
				if err != nil {
					t.Fatal(err)
				}
				if strings.Contains(string(out), marker) {
					t.Errorf("%s的展示记录里有原文：%s", name, out)
				}
			}
			if rows[0].Detail != raw {
				t.Error("库里的原始记录不改")
			}
		})
	}
}

// 阳性对照：读得出的同类记录照常展示（处理人变更带人名与留言），旧版本写下的纯文字类型照旧把原文放进 detail
func TestTimelineView_ReadableRecordsUnchanged(t *testing.T) {
	at := time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC)
	view := BuildTimelineView([]*aiops.IncidentTimeline{
		{Timestamp: at, EventType: aiops.TimelineHandedOff, Detail: `{"actor":"operator-a","to":"operator-b","note":"交给你"}`},
		{Timestamp: at, EventType: "legacy_kind", Detail: "旧版本写下的一句话"},
	})
	if view[0].Kind != aiops.TimelineItemHandedOff || view[0].Actor != "operator-a" || view[0].Target != "operator-b" || view[0].Note != "交给你" || view[0].Reason != "" {
		t.Errorf("读得出的转交：%+v", view[0])
	}
	if view[1].Kind != aiops.TimelineItemNote || view[1].Detail != "旧版本写下的一句话" || view[1].Reason != "" {
		t.Errorf("旧版本的纯文字记录：%+v", view[1])
	}
}

package incident

import (
	"reflect"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 调查没有完成：读回错误码、人点的还是自动、开始时刻与退回；谁点的、补充说明放进 actor / note（与认领转交同一处裁剪）
func TestBuildTimelineView_InvestigationFailed(t *testing.T) {
	view := BuildTimelineView([]*aiops.IncidentTimeline{
		entry(0, aiops.TimelineInvestigationFailed, `{"role":"analysis","trigger":"manual","auto":false,"errorCode":"ai_report_rejected",`+
			`"startedAt":"2026-12-08T09:00:00Z","requestedBy":"bob","note":"看一下 DNS","reportRejections":2,"rejectedParts":["change"]}`),
		entry(time.Minute, aiops.TimelineInvestigationFailed, `{"role":"background","trigger":"incident_created","auto":true,"errorCode":"ai_timeout","startedAt":"2026-12-08T09:01:00Z"}`),
		entry(2*time.Minute, aiops.TimelineInvestigationFailed, `不是 JSON`),
	})
	if len(view) != 3 {
		t.Fatalf("%+v", view)
	}
	m := view[0]
	if m.Kind != aiops.TimelineItemInvestigationFailed || m.Risk != nil || m.Actor != "bob" || m.Note != "看一下 DNS" || m.Failure == nil {
		t.Fatalf("人点的：%+v", m)
	}
	if f := m.Failure; f.ErrorCode != "ai_report_rejected" || f.Auto || f.Trigger != "manual" || f.Role != aiops.InvestigationRoleAnalysis ||
		!f.StartedAt.Equal(time.Date(2026, 12, 8, 9, 0, 0, 0, time.UTC)) || f.ReportRejections != 2 || !reflect.DeepEqual(f.RejectedParts, []string{"change"}) {
		t.Errorf("人点的那一次：%+v", f)
	}
	if a := view[1]; a.Kind != aiops.TimelineItemInvestigationFailed || a.Actor != "" || a.Failure == nil || !a.Failure.Auto ||
		a.Failure.ErrorCode != "ai_timeout" || a.Failure.RejectedParts == nil {
		t.Errorf("自动的（退回的栏给空数组）：%+v %+v", a, a.Failure)
	}
	if view[2].Kind != aiops.TimelineItemNote || view[2].Failure != nil {
		t.Errorf("读不出来的按原文：%+v", view[2])
	}
}

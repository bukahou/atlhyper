package aiops

import (
	"strings"
	"testing"
)

// 没有读调查结论的权限：调查没有完成那一条里被退回各处的原因（可能带模型交的值）清空，栏、类别、位置照留；原文与展示都裁，不改原对象
func TestIncidentDetailWithoutInvestigationText(t *testing.T) {
	raw := `{"role":"analysis","trigger":"manual","auto":false,"errorCode":"ai_report_rejected","startedAt":"2026-12-08T09:00:00Z","reportRejections":2,"rejectedParts":["change"],` +
		`"rejections":[{"round":3,"field":"proposals[0].change.image","section":"change","category":"invalid_value","detail":"写成 shop/web:latest，镜像要带明确的版本"}],"requestedBy":"bob","note":"看一下"}`
	src := &IncidentDetail{
		Timeline: []*IncidentTimeline{{EventType: TimelineInvestigationFailed, Detail: raw}, {EventType: TimelineClaimed, Detail: `{"actor":"bob"}`}},
		TimelineView: []IncidentTimelineItem{{Kind: TimelineItemInvestigationFailed, Actor: "bob", Failure: &InvestigationFailure{Role: InvestigationRoleAnalysis, ErrorCode: "ai_report_rejected",
			RejectedParts: []string{"change"}, Rejections: []InvestigationRejectedPoint{{Round: 3, Field: "proposals[0].change.image", Section: "change", Category: "invalid_value", Detail: "写成 shop/web:latest"}}}}},
	}
	got := src.WithoutInvestigationText()

	if strings.Contains(got.Timeline[0].Detail, "shop/web") || !strings.Contains(got.Timeline[0].Detail, `"field":"proposals[0].change.image"`) ||
		!strings.Contains(got.Timeline[0].Detail, `"category":"invalid_value"`) || !strings.Contains(got.Timeline[0].Detail, `"requestedBy":"bob"`) {
		t.Errorf("原文只去掉原因：%s", got.Timeline[0].Detail)
	}
	if got.Timeline[1].Detail != `{"actor":"bob"}` {
		t.Errorf("别的条目不动：%s", got.Timeline[1].Detail)
	}
	p := got.TimelineView[0].Failure.Rejections[0]
	if p.Detail != "" || p.Field != "proposals[0].change.image" || p.Section != "change" || p.Category != "invalid_value" || p.Round != 3 || got.TimelineView[0].Actor != "bob" {
		t.Errorf("展示只去掉原因：%+v", got.TimelineView[0])
	}
	if src.TimelineView[0].Failure.Rejections[0].Detail == "" || !strings.Contains(src.Timeline[0].Detail, "shop/web") {
		t.Error("不改原对象")
	}
}

// 读回库里那一条：旧记录没有 rejections 时给空数组
func TestParseInvestigationFailed_RejectionsDefault(t *testing.T) {
	d, err := ParseInvestigationFailed(`{"role":"analysis","trigger":"manual","auto":false,"errorCode":"ai_timeout","startedAt":"2026-12-08T09:00:00Z"}`)
	if err != nil || d.Rejections == nil || len(d.Rejections) != 0 {
		t.Fatalf("%+v %v", d, err)
	}
}

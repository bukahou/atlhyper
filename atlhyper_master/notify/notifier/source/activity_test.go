package source

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
)

// 只搬结构化字段；空值不写进详情
func TestActivityNotice(t *testing.T) {
	at := time.Date(2026, 12, 1, 8, 0, 0, 0, time.UTC)
	n := ActivityNotice(aiops.IncidentActivity{Kind: aiops.ActivityPlanRolledBack, IncidentID: "inc-1", At: at, Actor: "atlhyper",
		Plan: &aiops.PlanActivity{ID: "plan-1", Title: "调大内存", Target: "shop/deployment/api"}})
	if n.Kind != aiops.ActivityPlanRolledBack || n.IncidentID != "inc-1" || !n.CreatedAt.Equal(at) ||
		n.Detail(alert.NoticeDetailPlanID) != "plan-1" || n.Detail(alert.NoticeDetailPlanTarget) != "shop/deployment/api" {
		t.Errorf("说明: %+v", n)
	}
	if _, has := n.Details[alert.NoticeDetailPlanCode]; has {
		t.Errorf("空的结果代码不写: %+v", n.Details)
	}
	if _, has := n.Details[alert.NoticeDetailTo]; has {
		t.Errorf("没有转交对象不写: %+v", n.Details)
	}
}

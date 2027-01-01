package incidents

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

type auditPlans map[string]*database.ActionPlan

func (p auditPlans) Get(_ context.Context, id string) (*database.ActionPlan, error) {
	return p[id], nil
}

// 审计「对象」一栏：执行 AI 分析写事件的主体，方案（执行、留下）写方案的标题；查不到的不给，页面照写编号
func TestAuditTargetNames_AnalysisAndPlan(t *testing.T) {
	engine := &chainEngine{detail: &aiops.IncidentDetail{Incident: aiops.Incident{
		ID: "inc-1", SubjectType: "deployment", SubjectNamespace: "shop", SubjectName: "checkout",
	}}}
	q := &AIOpsQuery{aiopsEngine: engine, PlanTitles: auditPlans{"plan-1": {ID: "plan-1", Title: "把 checkout 调到 3 个副本"}}}
	analysis := database.AuditTarget{Kind: "ai_analysis", Name: "inc-1"}
	plan := database.AuditTarget{Kind: "action_plan", Name: "plan-1"}
	created := database.AuditTarget{Kind: "action_plan", Namespace: "shop", Name: "deployment/web"}
	got := q.AuditTargetNames(context.Background(), []database.AuditTarget{analysis, plan, created}, false)
	if want := (model.AuditTargetName{Name: "shop/checkout", SubjectType: "deployment"}); got[analysis] != want {
		t.Errorf("执行 AI 分析：%+v，要 %+v", got[analysis], want)
	}
	if want := (model.AuditTargetName{Name: "把 checkout 调到 3 个副本"}); got[plan] != want {
		t.Errorf("方案：%+v，要 %+v", got[plan], want)
	}
	if _, ok := got[created]; ok {
		t.Errorf("对象不是方案编号的不给名字：%+v", got[created])
	}
}

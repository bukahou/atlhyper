package handler

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/handler/handlertest"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// planAuditRepo 收下审计记录
type planAuditRepo struct{ records chan *database.AuditLog }

func (r *planAuditRepo) Create(_ context.Context, l *database.AuditLog) error {
	r.records <- l
	return nil
}

// approveAudited 经审计中间件批准一个方案，返回响应与这次的审计记录
func approveAudited(t *testing.T, plan *model.ActionPlan) (*httptest.ResponseRecorder, *database.AuditLog) {
	t.Helper()
	repo := &planAuditRepo{records: make(chan *database.AuditLog, 1)}
	h := NewPlansHandler(&fakePlanner{plan: plan})
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v2/plans/{id}/approve", middleware.NewAuditRecorder(repo, "").Record(middleware.AuditConfig{Action: "approve", Resource: "plan"})(h.Approve))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v2/plans/plan-1/approve", nil))
	select {
	case l := <-repo.records:
		return rec, l
	case <-time.After(2 * time.Second):
		t.Fatal("没有写入审计记录")
		return nil, nil
	}
}

// 批准后指令没能下发（方案失败、代码 not_issued）：审计记失败、不带指令号（指令历史里没有这条）；响应照旧给方案
func TestPlans_ApproveNotIssuedAuditedAsFailure(t *testing.T) {
	plan := handlertest.FullPlan()
	plan.Status = model.PlanFailed
	plan.Steps = []model.PlanStep{
		{At: "2026-12-01T05:01:00Z", Status: model.PlanExecuting, Actor: "alice", CommandID: "cmd-9"},
		{At: "2026-12-01T05:01:00Z", Status: model.PlanFailed, Actor: "atlhyper", CommandID: "cmd-9", Code: model.PlanCodeNotIssued},
	}
	rec, l := approveAudited(t, plan)
	if rec.Code != http.StatusOK {
		t.Fatalf("响应照旧 200 给方案：%d %s", rec.Code, rec.Body)
	}
	if l.Success || l.CommandID != "" {
		t.Errorf("没下发：审计记失败、不带指令号，实际 success=%v commandId=%q", l.Success, l.CommandID)
	}
	if l.ErrorMessage == http.StatusText(http.StatusOK) {
		t.Errorf("错误信息不写成状态码的「OK」：%q", l.ErrorMessage)
	}
}

// 阳性对照：真的下发了的，审计照旧记成功并带指令号（指令后来失败时审计跟着显示失败）
func TestPlans_ApproveIssuedAuditedWithCommand(t *testing.T) {
	plan := handlertest.FullPlan()
	plan.Status = model.PlanExecuting
	plan.Steps = []model.PlanStep{{At: "2026-12-01T05:01:00Z", Status: model.PlanExecuting, Actor: "alice", CommandID: "cmd-8", Unmet: []model.PlanCriterionResult{}}}
	_, l := approveAudited(t, plan)
	if !l.Success || l.CommandID != "cmd-8" {
		t.Errorf("下发了：审计记成功、带指令号，实际 success=%v commandId=%q", l.Success, l.CommandID)
	}
}

// 批准后指令没能下发、记失败也暂时写不进库：503 plan_result_pending（不当成批准成功），审计记失败、不带指令号
func TestPlans_ApproveResultPendingRecordedAsFailure(t *testing.T) {
	repo := &planAuditRepo{records: make(chan *database.AuditLog, 1)}
	h := NewPlansHandler(&fakePlanner{err: fmt.Errorf("%w: 入队失败", model.ErrPlanResultPending)})
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v2/plans/{id}/approve", middleware.NewAuditRecorder(repo, "").Record(middleware.AuditConfig{Action: "approve", Resource: "plan"})(h.Approve))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v2/plans/plan-1/approve", nil))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"code":"plan_result_pending"`) {
		t.Fatalf("响应：%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodPost, "/api/v2/plans/{id}/approve", http.StatusServiceUnavailable, rec.Body.Bytes())
	select {
	case l := <-repo.records:
		if l.Success || l.CommandID != "" {
			t.Errorf("审计记失败、不带指令号：success=%v commandId=%q", l.Success, l.CommandID)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("没有写入审计记录")
	}
}

// 人批准时缺的几项照常执行，批准那一刻缺的几项记进这次的审计；没记（改版前）的不写
func TestPlans_ApproveRecordsGapsInAudit(t *testing.T) {
	plan := handlertest.FullPlan()
	plan.Status = model.PlanExecuting
	plan.Steps = []model.PlanStep{{At: "2026-12-01T05:01:00Z", Status: model.PlanExecuting, Actor: "alice", CommandID: "cmd-8", Unmet: []model.PlanCriterionResult{}}}
	plan.ApprovalGaps = []model.PlanNeedGap{{Need: model.PlanNeedFreshData}, {Need: model.PlanNeedEvidence, Unverified: true}}
	rec, l := approveAudited(t, plan)
	if rec.Code != http.StatusOK || !l.Success {
		t.Fatalf("缺项不拦：%d success=%v", rec.Code, l.Success)
	}
	if l.PlanGapsJSON != `[{"need":"fresh_data","unverified":false},{"need":"evidence","unverified":true}]` {
		t.Errorf("审计记下批准那一刻缺的几项：%q", l.PlanGapsJSON)
	}
	plan.ApprovalGaps = []model.PlanNeedGap{}
	if _, l := approveAudited(t, plan); l.PlanGapsJSON != "[]" {
		t.Errorf("都齐记空数组：%q", l.PlanGapsJSON)
	}
	plan.ApprovalGaps = nil
	if _, l := approveAudited(t, plan); l.PlanGapsJSON != "" {
		t.Errorf("没记的不写：%q", l.PlanGapsJSON)
	}
}

// 来源的调查已被取代：409 plan_superseded（页面按码说），审计记失败
func TestPlans_ApproveSupersededConflict(t *testing.T) {
	repo := &planAuditRepo{records: make(chan *database.AuditLog, 1)}
	h := NewPlansHandler(&fakePlanner{err: model.ErrPlanSuperseded})
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v2/plans/{id}/approve", middleware.NewAuditRecorder(repo, "").Record(middleware.AuditConfig{Action: "approve", Resource: "plan"})(h.Approve))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v2/plans/plan-1/approve", nil))
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"code":"plan_superseded"`) {
		t.Fatalf("响应：%d %s", rec.Code, rec.Body)
	}
	contract.AssertResponse(t, http.MethodPost, "/api/v2/plans/{id}/approve", http.StatusConflict, rec.Body.Bytes())
	select {
	case l := <-repo.records:
		if l.Success || l.PlanGapsJSON != "" {
			t.Errorf("审计记失败：%+v", l)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("没有写入审计记录")
	}
}

// 手动建方案：对象是方案要改的那个对象（与容量页建方案同一种写法：命名空间 + 类型/名字）
func TestPlans_CreateRecordsAuditTarget(t *testing.T) {
	h := NewPlansHandler(&fakePlanner{})
	body := `{"clusterId":"c1","change":{"kind":"scale","target":{"kind":"Deployment","namespace":"shop-dev","name":"plan-sandbox"},"replicas":2}}`
	got := handlertest.AuditedTarget(t, "action_plan", "POST /api/v2/plans", http.MethodPost, "/api/v2/plans", body, h.Create)
	if got == nil || got.Namespace != "shop-dev" || got.Name != "deployment/plan-sandbox" {
		t.Errorf("对象：%+v", got)
	}
}

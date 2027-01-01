package actions

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// saveReport 往库里存一份报告，返回编号（保存先后 = 编号大小）
func (h *harness) saveReport(t *testing.T, incidentID, role string) int64 {
	t.Helper()
	r := &database.AIReport{IncidentID: incidentID, ClusterID: "c1", Role: role, Trigger: "manual", CreatedAt: h.clock}
	if err := h.db.AIReport.Create(context.Background(), r); err != nil {
		t.Fatal(err)
	}
	return r.ID
}

// proposeFrom 按第 reportID 份报告建一个改内存的方案
func (h *harness) proposeFrom(t *testing.T, reportID int64) *model.ActionPlan {
	t.Helper()
	if err := h.svc.ProposeFromReport(context.Background(), "c1", "inc-1", reportID, []model.InvestigationProposal{{Title: "调大内存", Change: memChange("1Gi")}}); err != nil {
		t.Fatal(err)
	}
	list, err := plansIn(h.svc, context.Background(), "c1", "inc-1")
	if err != nil || len(list) == 0 {
		t.Fatalf("建方案：%v", err)
	}
	return list[0]
}

func (h *harness) assertSupersededOnApprove(t *testing.T, id string) {
	t.Helper()
	_, err := h.svc.Approve(context.Background(), id, model.PlanActor{Name: "alice"})
	if !errors.Is(err, model.ErrPlanSuperseded) {
		t.Fatalf("来源的调查已被取代：拒绝批准：%v", err)
	}
	got := h.get(t, id)
	if got.Status != model.PlanExpired || lastCode(got) != model.PlanCodeSuperseded || got.ApprovedBy != "" || got.ApprovalGaps != nil {
		t.Errorf("作废（被取代），不留批准人与批准时的缺项：%s %q %q %+v", got.Status, lastCode(got), got.ApprovedBy, got.ApprovalGaps)
	}
	if len(h.cmds.reqs) != 0 {
		t.Errorf("没有下发：%d", len(h.cmds.reqs))
	}
}

// 新报告已经存下、作废更早方案那一步还没跑到：旧方案批不了，当场作废
func TestApprove_RejectedWhenNewerReportSavedBeforeSupersede(t *testing.T) {
	h := newHarness(t)
	old := h.saveReport(t, "inc-1", aiops.InvestigationRoleAnalysis)
	p := h.proposeFrom(t, old)
	h.saveReport(t, "inc-1", aiops.InvestigationRoleAnalysis)
	h.assertSupersededOnApprove(t, p.ID)
}

// 作废更早方案那一步查询失败（旧方案还在待批准）：旧方案同样批不了
func TestApprove_RejectedWhenSupersedeQueryFailed(t *testing.T) {
	h := newHarness(t)
	old := h.saveReport(t, "inc-1", aiops.InvestigationRoleAnalysis)
	p := h.proposeFrom(t, old)
	newer := h.saveReport(t, "inc-1", aiops.InvestigationRoleAnalysis)
	h.svc.SetIncidentRouting(IncidentRouting{Reports: &fakeReports{err: errors.New("库忙")}})
	if err := h.svc.SupersedeProposals(context.Background(), "c1", "inc-1", newer); err == nil {
		t.Fatal("作废那一步应失败")
	}
	if got := h.get(t, p.ID); got.Status != model.PlanProposed {
		t.Fatalf("作废没做成，旧方案还在待批准：%s", got.Status)
	}
	h.assertSupersededOnApprove(t, p.ID)
}

// 阳性对照：同一起事件只多了后台摘要、或别的事件有了新调查，原方案照常可批
func TestApprove_UnrelatedNewReportsDoNotBlock(t *testing.T) {
	h := newHarness(t)
	old := h.saveReport(t, "inc-1", aiops.InvestigationRoleAnalysis)
	p := h.proposeFrom(t, old)
	h.saveReport(t, "inc-1", "background")
	h.saveReport(t, "inc-2", aiops.InvestigationRoleAnalysis)
	if got := h.approveAndWait(t, p.ID); got.Status != model.PlanWatching || len(h.cmds.reqs) != 1 {
		t.Errorf("照常批准并执行：%s 指令 %d", got.Status, len(h.cmds.reqs))
	}
}

// 自动执行同样在批准的事务里核对：核对缺项之后、批准之前存下了更新的调查，也不执行（方案作废，审计记 409）
func TestAuto_SupersededAtApprovalNotExecuted(t *testing.T) {
	h := newHarness(t)
	old := h.saveReport(t, "inc-1", aiops.InvestigationRoleAnalysis)
	reports := h.autoReady(scaleAllowlist())
	reports.byIncident["inc-1"] = []int64{old} // 核对缺项时还看不到更新的那份
	reports.findings[old] = goodFindings
	h.saveReport(t, "inc-1", aiops.InvestigationRoleAnalysis)
	if err := h.svc.ProposeFromReport(context.Background(), "c1", "inc-1", old, []model.InvestigationProposal{{Title: "重启", Change: restartChange()}}); err != nil {
		t.Fatal(err)
	}
	h.svc.wg.Wait()
	list, _ := plansIn(h.svc, context.Background(), "c1", "inc-1")
	if len(list) != 1 || list[0].Status != model.PlanExpired || lastCode(list[0]) != model.PlanCodeSuperseded || len(h.cmds.reqs) != 0 {
		t.Fatalf("没执行、方案作废：%+v 指令 %d", list, len(h.cmds.reqs))
	}
	if len(h.audit.logs) != 1 || h.audit.logs[0].Success || h.audit.logs[0].StatusCode != 409 {
		t.Errorf("审计记 409：%+v", h.audit.logs)
	}
}

// 迟到的旧作废（按更早的报告）不撤掉更新报告给的方案
func TestSupersede_LateOlderDoesNotExpireNewer(t *testing.T) {
	h := newHarness(t)
	p := h.proposeFrom(t, 8)
	if err := h.svc.SupersedeProposals(context.Background(), "c1", "inc-1", 7); err != nil {
		t.Fatal(err)
	}
	if got := h.get(t, p.ID); got.Status != model.PlanProposed {
		t.Errorf("按报告 7 作废不动报告 8 的方案：%s", got.Status)
	}
}

// 更新的那份调查查的时候事件已变了样子（只存了报告、没动方案）：不算取代，原来的方案照样批得了、不缺「调查是最新的」
func TestApprove_OutdatedNewerReportDoesNotSupersede(t *testing.T) {
	h := newHarness(t)
	p := h.proposeFrom(t, h.saveReport(t, "inc-1", aiops.InvestigationRoleAnalysis))
	late := &database.AIReport{IncidentID: "inc-1", ClusterID: "c1", Role: aiops.InvestigationRoleAnalysis, Trigger: "manual", CreatedAt: h.clock, Outdated: model.ReportOutdatedRecovered}
	if err := h.db.AIReport.Create(context.Background(), late); err != nil {
		t.Fatal(err)
	}
	h.svc.SetIncidentRouting(IncidentRouting{Reports: h.db.AIReport})
	for _, g := range h.get(t, p.ID).Gaps {
		if g.Need == model.PlanNeedLatestReport {
			t.Errorf("不缺这一项：%+v", g)
		}
	}
	if got := h.approveAndWait(t, p.ID); got.Status != model.PlanWatching {
		t.Errorf("照样批准执行：%s", got.Status)
	}
}

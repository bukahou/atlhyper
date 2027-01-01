package actions

import (
	"context"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/command"
)

// 非重启的改动下结论时（达标、没达标要改回）记下改动生效是靠什么确认的：有 Agent 的执行回执（当场、或迟到写进指令历史）为 receipt；
// 结果没回来、只凭对象现值是方案设的值为 current_value。达标仍按现值判；没达标而没有回执的不改回去（见 verify_test.go）；对照：现值不是方案的值时照旧记「别处改过」、不记确认方式
func TestPlan_ConfirmedByReceiptOrCurrentValue(t *testing.T) {
	for _, tc := range []struct {
		name     string
		waitErr  error  // 等结果时的错误；nil = 当场回执成功
		lateAck  string // 之后指令历史里这条记成什么；空 = 不改
		after    func() (int32, string)
		wantStat string
		wantCode string
		wantBy   string
	}{
		{"有回执、达标", nil, "", func() (int32, string) { return 2, "1Gi" }, model.PlanSucceeded, model.PlanCodeCriteriaMet, model.PlanConfirmedByReceipt},
		{"结果没回来、现值对上、达标", fmt.Errorf("wait: %w", mq.ErrWaitTimeout), "", func() (int32, string) { return 2, "1Gi" }, model.PlanSucceeded, model.PlanCodeCriteriaMet, model.PlanConfirmedByCurrentValue},
		{"结果没回来、迟到的回执成功、达标", fmt.Errorf("wait: %w", mq.ErrWaitTimeout), command.StatusSuccess, func() (int32, string) { return 2, "1Gi" }, model.PlanSucceeded, model.PlanCodeCriteriaMet, model.PlanConfirmedByReceipt},
		{"结果没回来、现值对上、没达标：不改回", fmt.Errorf("wait: %w", mq.ErrWaitTimeout), "", func() (int32, string) { return 1, "1Gi" }, model.PlanFailed, model.PlanCodeResultUnverified, ""},
		{"有回执、没达标改回", nil, "", func() (int32, string) { return 1, "1Gi" }, model.PlanRolledBack, "", model.PlanConfirmedByReceipt},
		{"对照：现值已被改成别的", fmt.Errorf("wait: %w", mq.ErrWaitTimeout), "", func() (int32, string) { return 2, "2Gi" }, model.PlanFailed, model.PlanCodeChangedElsewhere, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			records := &fakeRecords{}
			h.svc.SetCommandRecords(records)
			h.cmds.err = tc.waitErr
			p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
			h.cmds.err = nil
			if tc.lateAck != "" {
				records.set(h.cmds.reqs[0].CommandID, tc.lateAck)
			}
			h.clock = h.clock.Add(11 * time.Minute)
			available, limit := tc.after()
			h.setSnap(takenAt(deploySnap(available, limit), h.clock, false))
			tickAndSettle(h.svc)
			h.svc.wg.Wait()
			got := h.get(t, p.ID)
			code := ""
			if tc.wantCode != "" {
				code = lastCode(got)
			}
			if got.Status != tc.wantStat || code != tc.wantCode || got.ConfirmedBy != tc.wantBy {
				t.Errorf("%s %q 确认方式 %q（要 %s %q %q）", got.Status, code, got.ConfirmedBy, tc.wantStat, tc.wantCode, tc.wantBy)
			}
		})
	}
}

// 改版前就下了结论的方案：没记确认方式，读出来为空串（不按现在的数据补）
func TestPlan_ConfirmedByOldRowsEmpty(t *testing.T) {
	h := newHarness(t)
	p := h.propose(t, memChange("1Gi"))
	h.planInState(t, p.ID, model.PlanProposed, model.PlanExecuting)
	ctx := context.Background()
	for _, st := range []database.ActionPlanStep{
		{At: h.clock, Status: model.PlanWatching, Actor: actorSystem, CommandID: "cmd-old"},
		{At: h.clock.Add(10 * time.Minute), Status: model.PlanSucceeded, Actor: actorSystem, Code: model.PlanCodeCriteriaMet},
	} {
		row, _ := h.svc.repo.Get(ctx, p.ID)
		from := row.Status
		row.Status = st.Status
		if ok, err := h.svc.repo.Transition(ctx, row, from, st); !ok || err != nil {
			t.Fatal(err)
		}
	}
	if got := h.get(t, p.ID); got.Status != model.PlanSucceeded || got.ConfirmedBy != "" {
		t.Errorf("原样读出、没记确认方式：%s %q", got.Status, got.ConfirmedBy)
	}
}

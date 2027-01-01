package actions

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 时间线与通知带上这一步说的那条指令执行没有：没有回执的只说现值相符，⛔ 不当成执行完成；改回去那一步说的是改回去的指令
func TestFacts_TimelineAndNoticeSayExecution(t *testing.T) {
	for name, tc := range map[string]struct {
		waitErr   error
		available int32
		want      []string // 时间线：类型/执行没有
	}{
		"有回执、达标":  {nil, 2, []string{"plan_approved/", "plan_executed/confirmed", "plan_succeeded/confirmed"}},
		"没有回执、达标": {mq.ErrWaitTimeout, 2, []string{"plan_approved/", "plan_executed/unknown", "plan_succeeded/current_value"}},
		"有回执、改回去": {nil, 1, []string{"plan_approved/", "plan_executed/confirmed", "plan_rolled_back/confirmed"}},
	} {
		t.Run(name, func(t *testing.T) {
			h := newHarness(t)
			tl := h.withTimeline()
			h.cmds.err = tc.waitErr
			p := h.approveAndWait(t, h.propose(t, memChange("1Gi")).ID)
			h.cmds.err = nil
			h.clock = h.clock.Add(11 * time.Minute)
			h.setSnap(takenAt(deploySnap(tc.available, "1Gi"), h.clock, false))
			tickAndSettle(h.svc)
			got := []string{}
			for _, r := range tl.rows {
				var d aiops.PlanStepDetail
				if err := json.Unmarshal([]byte(r.Detail), &d); err != nil {
					t.Fatal(err)
				}
				got = append(got, r.EventType+"/"+d.Execution)
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("时间线 %v，期望 %v", got, tc.want)
			}
			last := h.activity.list[len(h.activity.list)-1]
			if want := tc.want[len(tc.want)-1]; string(last.Kind)+"/"+last.Plan.Execution != want {
				t.Errorf("通知 %s/%s，期望 %s", last.Kind, last.Plan.Execution, want)
			}
			if facts := h.get(t, p.ID).Facts; facts.Execution == "" || facts.Criteria == model.PlanCriteriaWaiting {
				t.Errorf("方案详情：%+v", facts)
			}
		})
	}
}

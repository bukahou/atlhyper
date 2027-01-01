package actions

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
)

// 方案服务读到的处理方式与 model.HandlingAt 一致（给模型的交报告说明按 HandlingAt 写）
func TestPlanPolicy_FollowsHandlingAt(t *testing.T) {
	ctx := context.Background()
	s, _ := autonomyForTest(t, "auto")
	rule := model.AutonomyRule{Change: model.ChangeRestart, TargetKinds: []string{"Deployment"}}
	for _, lv := range model.AutonomyLevels {
		up := model.AutonomyUpdate{Level: level(lv)}
		if lv == model.AutonomyAct {
			up.Allowlist = []model.AutonomyRule{rule}
		}
		if _, err := s.SetAutonomy(ctx, up, "alice"); err != nil {
			t.Fatalf("%d 档：%v", lv, err)
		}
		p, err := s.PlanPolicy(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if h := model.HandlingAt(lv); p.Propose != h.Propose || p.AutoExecute != h.AutoExecute {
			t.Errorf("%d 档：方案服务 %+v，HandlingAt %+v", lv, p, h)
		}
	}
}

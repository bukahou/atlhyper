package actions

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
)

// 能不能改回去在建方案时就按对象现在的值算（不只看改动类型）：原来没设的项改不回去；看的时候按现在的值重算
func TestPlan_ReversibleFromCurrentValues(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	target := model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}

	cpu := h.propose(t, &model.PlanChange{Kind: model.ChangeSetResources, Target: target, Container: "postgres", Requests: map[string]string{"cpu": "500m"}})
	if cpu.Reversible || cpu.IrreversibleReason != model.PlanIrreversibleUnset {
		t.Errorf("原来没有 CPU 请求：改不回去，实际 reversible=%v reason=%q", cpu.Reversible, cpu.IrreversibleReason)
	}
	if mem := h.propose(t, memChange("1Gi")); !mem.Reversible || mem.IrreversibleReason != "" {
		t.Errorf("原来有内存上限：能改回，实际 reversible=%v reason=%q", mem.Reversible, mem.IrreversibleReason)
	}
	if r := h.propose(t, &model.PlanChange{Kind: model.ChangeRestart, Target: target}); r.Reversible || r.IrreversibleReason != model.PlanIrreversibleRestart {
		t.Errorf("重启：改不回去，实际 reversible=%v reason=%q", r.Reversible, r.IrreversibleReason)
	}
	if c := h.propose(t, &model.PlanChange{Kind: model.ChangeSetResources, Target: target, Container: "sidecar", Limits: map[string]string{"memory": "1Gi"}}); c.Reversible || c.IrreversibleReason != model.PlanIrreversibleTargetMissing {
		t.Errorf("容器不在：改不回去，实际 reversible=%v reason=%q", c.Reversible, c.IrreversibleReason)
	}

	// 后来对象上设了 CPU 请求：再看时按现在的值算
	snap := deploySnap(2, "512Mi")
	snap.Deployments[0].Template.Containers[0].Requests = map[string]string{"cpu": "250m"}
	h.setSnap(snap)
	if got, _ := h.svc.Get(ctx, cpu.ID); !got.Reversible || got.IrreversibleReason != "" {
		t.Errorf("现在有 CPU 请求了：能改回，实际 reversible=%v reason=%q", got.Reversible, got.IrreversibleReason)
	}
}

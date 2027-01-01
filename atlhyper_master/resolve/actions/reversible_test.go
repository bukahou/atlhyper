package actions

import (
	"context"
	"errors"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// 待批准时说的「找不到 / 核对不了」与批准时同一个 TargetInSnapshot 的结果一致：
// 这一类采到了、对象或容器不在 → target_missing，批准拦下、留在待批准；
// 这一类这一轮没采到或还没有快照、对象或容器又不在列表里 → target_unverified，批准照样执行、改不回；
// 沿用的列表里有对象与容器 → 按沿用的值说能改回，批准时也按它记原值
func TestPlan_IrreversibleMatchesApproveCheck(t *testing.T) {
	ctx := context.Background()
	stale := func(unavailable bool, deploys ...cluster.Deployment) *cluster.ClusterSnapshot {
		return &cluster.ClusterSnapshot{Deployments: deploys, StaleKinds: []cluster.StaleKind{{Kind: cluster.StaleKindDeployments, Unavailable: unavailable}}}
	}
	carried := deploySnap(2, "512Mi").Deployments[0]
	sidecar := &model.PlanChange{Kind: model.ChangeSetResources, Target: model.PlanTarget{Kind: "Deployment", Namespace: "data", Name: "db"}, Container: "sidecar", Limits: map[string]string{"memory": "1Gi"}}
	for _, c := range []struct {
		name   string
		snap   *cluster.ClusterSnapshot // 看方案与批准时的快照（建方案时是 deploySnap）
		change *model.PlanChange
		reason string
	}{
		{"这一类采到了、对象没了", &cluster.ClusterSnapshot{}, memChange("1Gi"), model.PlanIrreversibleTargetMissing},
		{"这一类采到了、容器不在", deploySnap(2, "512Mi"), sidecar, model.PlanIrreversibleTargetMissing},
		{"这一类没采到（留空）", stale(true), memChange("1Gi"), model.PlanIrreversibleTargetUnverified},
		{"这一类没采到（沿用）、容器不在沿用的列表里", stale(false, carried), sidecar, model.PlanIrreversibleTargetUnverified},
		{"还没有快照", nil, memChange("1Gi"), model.PlanIrreversibleTargetUnverified},
		{"这一类没采到（沿用）、对象与容器在沿用的列表里", stale(false, carried), memChange("1Gi"), ""},
	} {
		h := newHarness(t)
		p := h.propose(t, c.change)
		h.setSnap(c.snap)
		got := h.get(t, p.ID)
		if got.IrreversibleReason != c.reason || got.Reversible != (c.reason == "") {
			t.Errorf("%s：待批准时 reversible=%v reason=%q，要 reason=%q", c.name, got.Reversible, got.IrreversibleReason, c.reason)
		}
		_, err := h.svc.Approve(ctx, p.ID, model.PlanActor{Name: "alice"})
		h.svc.wg.Wait()
		after := h.get(t, p.ID)
		if c.reason == model.PlanIrreversibleTargetMissing {
			if !errors.Is(err, model.ErrPlanTargetMissing) || after.Status != model.PlanProposed {
				t.Errorf("%s：说找不到的，批准要拦下、留在待批准：%v %s", c.name, err, after.Status)
			}
			continue
		}
		if err != nil || after.Status == model.PlanProposed || after.Reversible != got.Reversible {
			t.Errorf("%s：批准照样执行，能不能改回与待批准时说的一致：%v %s reversible=%v（待批准时 %v）", c.name, err, after.Status, after.Reversible, got.Reversible)
		}
	}
}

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

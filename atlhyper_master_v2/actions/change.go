package actions

import (
	"maps"

	"AtlHyper/atlhyper_master_v2/model"
	modelv3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
)

// beforeOf 从快照记下改动前的值（同一形状的改动，执行它就改回去）；对象不在、或某项原来没有值（改回去没法「删掉」它）时为 nil
func beforeOf(snap *cluster.ClusterSnapshot, c model.PlanChange) *model.PlanChange {
	if snap == nil || !c.Reversible() {
		return nil
	}
	w := findWorkload(snap, c.Target.Kind, c.Target.Namespace, c.Target.Name)
	if w == nil {
		return nil
	}
	before := model.PlanChange{Kind: c.Kind, Target: c.Target, Container: c.Container}
	if c.Kind == model.ChangeRollbackImage {
		before.Kind = model.ChangeUpdateImage // 改回去 = 换回现在的镜像（再「回到上一次」会找到别的版本）
	}
	switch before.Kind {
	case model.ChangeScale:
		if w.replicas == nil {
			return nil
		}
		r := *w.replicas
		before.Replicas = &r
	case model.ChangeUpdateImage:
		ct := w.container(c.Container)
		if ct == nil {
			return nil
		}
		before.Image = ct.Image
	case model.ChangeSetResources:
		ct := w.container(c.Container)
		if ct == nil {
			return nil
		}
		var ok bool
		if before.Requests, ok = pick(ct.Requests, c.Requests); !ok {
			return nil
		}
		if before.Limits, ok = pick(ct.Limits, c.Limits); !ok {
			return nil
		}
	}
	return &before
}

// reversibility 这个改动对这个对象现在能不能改回去，不能时给原因（model.PlanIrreversible*）。
// 与批准时记原值（beforeOf）同一个判断：批准前弹窗说的与批准后实际的一致。
// 对象或容器不在快照的列表里时，「批准时会不会拦下」按批准时同一个 TargetInSnapshot 的结果分：
// 核对了且不在 → target_missing（批准拦下）；核对不了（这一类这一轮没采到、还没有快照）→ target_unverified（照样执行）
func reversibility(snap *cluster.ClusterSnapshot, c model.PlanChange) (bool, string) {
	if !c.Reversible() {
		return false, model.PlanIrreversibleRestart
	}
	w := findWorkload(snap, c.Target.Kind, c.Target.Namespace, c.Target.Name)
	if w == nil || (c.Kind != model.ChangeScale && w.container(c.Container) == nil) {
		if TargetInSnapshot(snap, c).Missing() {
			return false, model.PlanIrreversibleTargetMissing
		}
		return false, model.PlanIrreversibleTargetUnverified
	}
	if beforeOf(snap, c) == nil {
		return false, model.PlanIrreversibleUnset
	}
	return true, ""
}

// pick 取出 changed 里每一项的原值；有一项原来没有值时 ok = false
func pick(current, changed map[string]string) (map[string]string, bool) {
	if len(changed) == 0 {
		return nil, true
	}
	out := make(map[string]string, len(changed))
	for k := range maps.Keys(changed) {
		v, has := current[k]
		if !has || v == "" {
			return nil, false
		}
		out[k] = v
	}
	return out, true
}

// currentMatches 快照里对象现在的值是不是就是 c 设的值（只看 c 改到的那几项）。
// 对象或容器不在、重启这类看不出值的改动：known = false
func currentMatches(snap *cluster.ClusterSnapshot, c model.PlanChange) (match, known bool) {
	if snap == nil {
		return false, false
	}
	w := findWorkload(snap, c.Target.Kind, c.Target.Namespace, c.Target.Name)
	if w == nil {
		return false, false
	}
	kind := c.Kind
	if kind == model.ChangeRollbackImage {
		kind = model.ChangeUpdateImage
	}
	switch kind {
	case model.ChangeScale:
		if w.replicas == nil {
			return false, false
		}
		return c.Replicas != nil && *w.replicas == *c.Replicas, true
	case model.ChangeUpdateImage:
		ct := w.container(c.Container)
		if ct == nil {
			return false, false
		}
		return ct.Image == c.Image, true
	case model.ChangeSetResources:
		ct := w.container(c.Container)
		if ct == nil {
			return false, false
		}
		return sameQuantities(ct.Requests, c.Requests) && sameQuantities(ct.Limits, c.Limits), true
	}
	return false, false
}

// sameQuantities want 里每一项在 current 里都有、且数量相等（1Gi 与 1024Mi 算相等：K8s 会改写成规范写法）
func sameQuantities(current, want map[string]string) bool {
	for k, w := range want {
		v, ok := current[k]
		if !ok {
			return false
		}
		switch k {
		case "cpu":
			if modelv3.ParseCPU(v) != modelv3.ParseCPU(w) {
				return false
			}
		case "memory":
			if modelv3.ParseMemory(v) != modelv3.ParseMemory(w) {
				return false
			}
		default:
			if v != w {
				return false
			}
		}
	}
	return true
}

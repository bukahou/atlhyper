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
	d := findDeployment(snap, c.Target.Namespace, c.Target.Name)
	if d == nil {
		return nil
	}
	before := model.PlanChange{Kind: c.Kind, Target: c.Target, Container: c.Container}
	switch c.Kind {
	case model.ChangeScale:
		r := d.Summary.Replicas
		if d.Spec.Replicas != nil {
			r = *d.Spec.Replicas
		}
		before.Replicas = &r
	case model.ChangeUpdateImage:
		ct := findContainer(d, c.Container)
		if ct == nil {
			return nil
		}
		before.Image = ct.Image
	case model.ChangeSetResources:
		ct := findContainer(d, c.Container)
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

func findDeployment(snap *cluster.ClusterSnapshot, ns, name string) *cluster.Deployment {
	for i := range snap.Deployments {
		if d := &snap.Deployments[i]; d.Summary.Namespace == ns && d.Summary.Name == name {
			return d
		}
	}
	return nil
}

func findContainer(d *cluster.Deployment, name string) *cluster.ContainerDetail {
	for i := range d.Template.Containers {
		if c := &d.Template.Containers[i]; c.Name == name {
			return c
		}
	}
	return nil
}

// currentMatches 快照里对象现在的值是不是就是 c 设的值（只看 c 改到的那几项）。
// 对象或容器不在、重启这类看不出值的改动：known = false
func currentMatches(snap *cluster.ClusterSnapshot, c model.PlanChange) (match, known bool) {
	if snap == nil {
		return false, false
	}
	d := findDeployment(snap, c.Target.Namespace, c.Target.Name)
	if d == nil {
		return false, false
	}
	switch c.Kind {
	case model.ChangeScale:
		r := d.Summary.Replicas
		if d.Spec.Replicas != nil {
			r = *d.Spec.Replicas
		}
		return c.Replicas != nil && r == *c.Replicas, true
	case model.ChangeUpdateImage:
		ct := findContainer(d, c.Container)
		if ct == nil {
			return false, false
		}
		return ct.Image == c.Image, true
	case model.ChangeSetResources:
		ct := findContainer(d, c.Container)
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

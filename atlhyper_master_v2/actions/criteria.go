package actions

import (
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// 观察期与判定的业务参数（后端定，随方案给出）
const (
	defaultWatch = 10 * time.Minute
)

// defaultCriteria 改一个 Deployment 后的成功条件：副本全部可用、观察期内没有容器被终止过
func defaultCriteria(c model.PlanChange) []model.PlanCriterion {
	key := c.EntityKey()
	return []model.PlanCriterion{
		{Metric: model.CriterionAvailable, EntityKey: key, Op: "gte", Value: 1},
		{Metric: model.CriterionRestarts, EntityKey: key, Op: "lte", Value: 0},
	}
}

// evaluate 观察期结束时逐条判；取不到数（对象不在、快照没有）算没达标
func evaluate(snap *cluster.ClusterSnapshot, c model.PlanChange, criteria []model.PlanCriterion, watchStart time.Time) bool {
	if snap == nil {
		return false
	}
	d := findDeployment(snap, c.Target.Namespace, c.Target.Name)
	if d == nil {
		return false
	}
	for _, cr := range criteria {
		v, ok := measure(snap, d, cr.Metric, watchStart)
		if !ok || !compare(v, cr.Op, cr.Value) {
			return false
		}
	}
	return true
}

func measure(snap *cluster.ClusterSnapshot, d *cluster.Deployment, metric string, watchStart time.Time) (float64, bool) {
	switch metric {
	case model.CriterionAvailable:
		if d.Summary.Replicas == 0 {
			return 1, true
		}
		return float64(d.Summary.Available) / float64(d.Summary.Replicas), true
	case model.CriterionRestarts:
		pods, _ := snap.PodsOwnedBy(d.Summary.Namespace, "Deployment", d.Summary.Name)
		n := 0
		for _, p := range pods {
			for _, c := range p.Containers {
				if t, err := time.Parse(time.RFC3339, c.LastTerminationTime); err == nil && !t.Before(watchStart) {
					n++
				}
			}
		}
		return float64(n), true
	}
	return 0, false
}

func compare(v float64, op string, target float64) bool {
	switch op {
	case "eq":
		return v == target
	case "lte":
		return v <= target
	case "gte":
		return v >= target
	}
	return false
}

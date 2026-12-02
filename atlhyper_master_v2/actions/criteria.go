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

// verdict 一轮判断的结果
type verdict int

const (
	verdictPending verdict = iota // 还没到期，也没有提前不达标的
	verdictMet
	verdictNotMet
	verdictMissing // 对象不在了
)

// earlyFail 这一项一旦不满足就不会再满足（只增不减）：观察期内随时可判没达标
var earlyFail = map[string]bool{model.CriterionRestarts: true}

// evaluate 一轮判断：只增不减的那几项随时判，其余期满才判（滚动更新中途可用副本会掉）
func evaluate(snap *cluster.ClusterSnapshot, c model.PlanChange, criteria []model.PlanCriterion, watchStart time.Time, due bool) verdict {
	d := findDeployment(snap, c.Target.Namespace, c.Target.Name)
	if d == nil {
		return verdictMissing
	}
	failed := false
	for _, cr := range criteria {
		v, ok := measure(snap, d, cr.Metric, watchStart)
		if ok && compare(v, cr.Op, cr.Value) {
			continue
		}
		if earlyFail[cr.Metric] {
			return verdictNotMet
		}
		failed = true
	}
	switch {
	case !due:
		return verdictPending
	case failed:
		return verdictNotMet
	}
	return verdictMet
}

func measure(snap *cluster.ClusterSnapshot, d *cluster.Deployment, metric string, watchStart time.Time) (float64, bool) {
	switch metric {
	case model.CriterionAvailable:
		want := d.Summary.Replicas
		if want == 0 {
			return 1, true
		}
		// 滚动更新卡住（新 Pod 起不来）时旧 Pod 仍可用：要新模板的副本都起来、且没有起不来的，才算全部可用
		if d.Summary.Unavailable > 0 {
			return float64(max(want-d.Summary.Unavailable, 0)) / float64(want), true
		}
		return float64(min(d.Summary.Available, d.Summary.Updated)) / float64(want), true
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

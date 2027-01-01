package actions

import (
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// 方案改的是不是同一个对象：同名删掉重建的对象 UID 不同。建方案时按那时的快照记下（rememberTarget），批准时核对过是同一个之后
// 按批准那一刻的快照重记；批准、重启后接手、观察、第一次改回去、接着改回去都在下发或下结论之前核对（targetReplaced），
// 与托管核对（takeoverOf）放在一起。旧版 Agent 不带 UID：按创建时间核对（弱核对，同一秒删掉重建的认不出；
// 待批准的方案缺「改的对象带 UID」一项）。改版前建的方案什么都没记：对象建于方案之后的算重建过

// rememberTarget 按快照记下方案改的是哪一个对象；对象不在快照里时不改
func rememberTarget(p *model.ActionPlan, snap *cluster.ClusterSnapshot) {
	t := p.Change.Target
	if w := findWorkload(snap, t.Kind, t.Namespace, t.Name); w != nil {
		p.TargetUID, p.TargetCreatedAt = w.uid, secondOf(w.createdAt)
	}
}

// targetReplaced 快照里同名的对象已不是方案记下的那一个：两边都有 UID 时比 UID；否则两边都有创建时间时比创建时间（弱核对）；
// 方案什么都没记（改版前、建方案时对象不在或没有快照）时，对象建于方案之后算重建过。对象不在、什么都比不了时为 false
// （对象不在由各处的「对象不在」处理）
func targetReplaced(p *model.ActionPlan, snap *cluster.ClusterSnapshot) bool {
	t := p.Change.Target
	w := findWorkload(snap, t.Kind, t.Namespace, t.Name)
	if w == nil {
		return false
	}
	created := secondOf(w.createdAt)
	switch {
	case p.TargetUID != "" && w.uid != "":
		return p.TargetUID != w.uid
	case !p.TargetCreatedAt.IsZero() && !created.IsZero():
		return !p.TargetCreatedAt.Equal(created)
	case p.TargetUID == "" && p.TargetCreatedAt.IsZero() && !created.IsZero():
		planCreated, err := time.Parse(time.RFC3339, p.CreatedAt)
		return err == nil && created.After(planCreated)
	}
	return false
}

// targetWithoutUID 快照里有这个对象、但不带 UID（旧版 Agent）：是不是同一个对象只能按创建时间核对
func targetWithoutUID(snap *cluster.ClusterSnapshot, t model.PlanTarget) bool {
	w := findWorkload(snap, t.Kind, t.Namespace, t.Name)
	return w != nil && w.uid == ""
}

// secondOf 创建时间按秒（K8s 的创建时间只到秒，存库也按秒）；零值照旧
func secondOf(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	return t.UTC().Truncate(time.Second)
}

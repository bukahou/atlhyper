package actions

import (
	"errors"
	"fmt"
	"sort"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// CheckTarget 见 Planner：按这个集群的最新快照核对；快照读不到时返回错误（调用方放行，⛔ 不当成不在）
func (s *PlanService) CheckTarget(clusterID string, c model.PlanChange) (model.ChangeTargetCheck, error) {
	snap, err := s.snaps.GetSnapshot(clusterID)
	if err != nil {
		return model.ChangeTargetCheck{}, fmt.Errorf("读快照: %w", err)
	}
	return TargetInSnapshot(snap, c), nil
}

// TargetInSnapshot 改动的对象与容器在不在这份快照里（对象按类型、命名空间、名字找；容器只看换镜像、改资源、回到上一次的镜像）；
// 回到上一次的镜像在对象与容器都在时，再按建方案同一套规则看能不能定出镜像。
// 没有快照、或对象这一类这一轮没采到时不核对：列表是沿用上一轮的或空的，刚建的对象可能不在里面
func TargetInSnapshot(snap *cluster.ClusterSnapshot, c model.PlanChange) model.ChangeTargetCheck {
	if snap == nil {
		return model.ChangeTargetCheck{Skipped: model.TargetCheckNoSnapshot}
	}
	if !snap.WorkloadsCollected(c.Target.Kind) {
		return model.ChangeTargetCheck{Skipped: model.TargetCheckNotCollected}
	}
	w := findWorkload(snap, c.Target.Kind, c.Target.Namespace, c.Target.Name)
	if w == nil {
		return model.ChangeTargetCheck{TargetMissing: true,
			SameNameKinds: sameNameKinds(snap, c.Target), Siblings: workloadNames(snap, c.Target.Kind, c.Target.Namespace)}
	}
	if ownWorkload(snap, c) {
		return model.ChangeTargetCheck{OwnWorkload: true}
	}
	out := model.ChangeTargetCheck{Containers: make([]string, len(w.template.Containers))}
	for i, ct := range w.template.Containers {
		out.Containers[i] = ct.Name
	}
	out.ContainerMissing = c.ChangesContainer() && w.container(c.Container) == nil
	out.ContainerIsSidecar = out.ContainerMissing && w.hasSidecar(c.Container)
	if c.Kind == model.ChangeRollbackImage && !out.ContainerMissing {
		out.Rollback = rollbackProblem(snap, c)
		if out.Rollback == model.TargetRollbackNoHistory {
			out.CurrentImage = w.template.Containers[0].Image
		}
	}
	return out
}

// ownWorkload 改的是 AtlHyper 自己的工作负载、而这种改动对它不做：与下发前、Station 写之前同一份名单、同一个判断
func ownWorkload(snap *cluster.ClusterSnapshot, c model.PlanChange) bool {
	action, _, err := c.Command()
	if err != nil || !command.RefusedOnOwnWorkload(action) {
		return false
	}
	own, _ := snap.OwnWorkload(c.Target.Kind, c.Target.Namespace, c.Target.Name)
	return own
}

// refuseOwnWorkload 这种改动不给 AtlHyper 自己的工作负载建方案。快照读不到、这一类没采到时核对不了，放行：下发前还要再判
func (s *PlanService) refuseOwnWorkload(clusterID string, c model.PlanChange) error {
	if check, err := s.CheckTarget(clusterID, c); err == nil && check.OwnWorkload {
		return fmt.Errorf("%w：%s", model.ErrPlanOwnWorkload, c.EntityKey())
	}
	return nil
}

// refuseSidecar 要改的是 sidecar 时不建方案：现在只能改主容器（照主容器的写法改，会新加一个同名的主容器）。
// 快照读不到、对象这一类没采到时核对不了，放行：执行方自己也会拒绝
func (s *PlanService) refuseSidecar(clusterID string, c model.PlanChange) error {
	if check, err := s.CheckTarget(clusterID, c); err == nil && check.ContainerIsSidecar {
		return fmt.Errorf("%w：%s 是 sidecar，还不能在这里改", model.ErrPlanInvalid, c.Container)
	}
	return nil
}

// rollbackProblem 回到上一次的镜像定不出镜像的原因（model.TargetRollback*）；定得出时为空串。
// ReplicaSet 这一轮没采到时不判「没有别的镜像」（历史是沿用的或空的），只判是不是第一个容器
func rollbackProblem(snap *cluster.ClusterSnapshot, c model.PlanChange) string {
	_, err := previousImage(snap, c.Target.Namespace, c.Target.Name, c.Container)
	switch {
	case errors.Is(err, errRollbackNotFirst):
		return model.TargetRollbackNotFirst
	case errors.Is(err, errRollbackNoHistory) && snap.ReplicaSetsCollected():
		return model.TargetRollbackNoHistory
	}
	return ""
}

// sameNameKinds 同一命名空间里同名的别的工作负载类型
func sameNameKinds(snap *cluster.ClusterSnapshot, t model.PlanTarget) []string {
	var kinds []string
	for _, k := range model.PlanTargetKinds {
		if k != t.Kind && findWorkload(snap, k, t.Namespace, t.Name) != nil {
			kinds = append(kinds, k)
		}
	}
	return kinds
}

// workloadNames 这个命名空间里这一类工作负载的名字（按名字排）
func workloadNames(snap *cluster.ClusterSnapshot, kind, ns string) []string {
	var names []string
	add := func(namespace, name string) {
		if namespace == ns {
			names = append(names, name)
		}
	}
	switch kind {
	case "Deployment":
		for i := range snap.Deployments {
			add(snap.Deployments[i].Summary.Namespace, snap.Deployments[i].Summary.Name)
		}
	case "StatefulSet":
		for i := range snap.StatefulSets {
			add(snap.StatefulSets[i].Summary.Namespace, snap.StatefulSets[i].Summary.Name)
		}
	case "DaemonSet":
		for i := range snap.DaemonSets {
			add(snap.DaemonSets[i].Summary.Namespace, snap.DaemonSets[i].Summary.Name)
		}
	}
	sort.Strings(names)
	return names
}

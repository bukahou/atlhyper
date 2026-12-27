package cluster

import "AtlHyper/model_v3/owncred"

// AtlHyper 自己的工作负载：主控、Station、每台节点上的 Agent。它们的镜像与副本数不能在页面上改（command.RefusedOnOwnWorkload）。
// 主控按快照判（下发之前、建方案时、页面上写明），Station 写之前按现场再判一次，用的是这里同一个函数。

// IsOwnWorkload 这个工作负载跑的是不是 AtlHyper 自己的程序。runs 是它跑的 Pod：按模板造的，或名下现有的。
//
//   - 容器从环境变量读只有 AtlHyper 才读的名字（owncred.IsProgramVariable）：同一集群里另一套 AtlHyper 的也认得出
//   - 在 Station 自己的命名空间里，却一个自己的 Pod 都认不出来：说明认的办法在这里不管用，整个命名空间都算
//
// 要读的键读不到时返回错误，调用方按是自己的处理
func IsOwnWorkload(namespace string, runs []*Pod, scope OwnScope) (bool, error) {
	for _, p := range runs {
		if own, err := p.reads(owncred.IsProgramVariable, scope.Keys); own || err != nil {
			return true, err
		}
	}
	if scope.StationNamespace == "" || scope.StationNamespace != namespace {
		return false, nil
	}
	for i := range scope.Pods {
		p := &scope.Pods[i]
		if p.Summary.Namespace != namespace {
			continue
		}
		own, err := p.reads(owncred.IsProgramVariable, scope.Keys)
		if err != nil {
			return true, err
		}
		if own {
			return false, nil // 认的办法管用，只是它不是
		}
	}
	return true, nil
}

// OwnWorkload 按快照判断：这个工作负载（Deployment / StatefulSet / DaemonSet）是不是 AtlHyper 自己的（IsOwnWorkload）。
// 快照里没有它时 found 为假
func (s *ClusterSnapshot) OwnWorkload(kind, namespace, name string) (own, found bool) {
	template := s.workloadTemplate(kind, namespace, name)
	if template == nil {
		return false, false
	}
	// 模板里不带跑完就退的初始化容器（每台节点上的 Agent 靠它认），所以名下现有的 Pod 也看
	runs := []*Pod{template.asPod(namespace)}
	for i := range s.Pods {
		if p := &s.Pods[i]; p.Summary.Namespace == namespace && s.runsUnder(p, kind, name) {
			runs = append(runs, p)
		}
	}
	own, err := IsOwnWorkload(namespace, runs, OwnScope{StationNamespace: s.AgentNamespace, Pods: s.Pods, Keys: s.envKeysIn(namespace)})
	return own || err != nil, true
}

// runsUnder 这个 Pod 的直接属主或再上一级（ReplicaSet → Deployment）是不是这个工作负载
func (s *ClusterSnapshot) runsUnder(p *Pod, kind, name string) bool {
	if p.Summary.OwnerKind == kind {
		return p.Summary.OwnerName == name
	}
	if kind != "Deployment" || p.Summary.OwnerKind != "ReplicaSet" {
		return false
	}
	up := s.ownerOf(p.Summary.Namespace, p.Summary.OwnerKind, p.Summary.OwnerName)
	return up != nil && up.Kind == kind && up.Name == name
}

func (s *ClusterSnapshot) workloadTemplate(kind, namespace, name string) *PodTemplate {
	switch kind {
	case "Deployment":
		for i := range s.Deployments {
			if d := &s.Deployments[i]; d.Summary.Namespace == namespace && d.Summary.Name == name {
				return &d.Template
			}
		}
	case "StatefulSet":
		for i := range s.StatefulSets {
			if d := &s.StatefulSets[i]; d.Summary.Namespace == namespace && d.Summary.Name == name {
				return &d.Template
			}
		}
	case "DaemonSet":
		for i := range s.DaemonSets {
			if d := &s.DaemonSets[i]; d.Summary.Namespace == namespace && d.Summary.Name == name {
				return &d.Template
			}
		}
	}
	return nil
}

// asPod 按模板造一个 Pod，只带判断要看的：各容器从哪读环境变量
func (t *PodTemplate) asPod(namespace string) *Pod {
	p := &Pod{Summary: PodSummary{Namespace: namespace}}
	for _, c := range t.LongRunning() {
		p.Containers = append(p.Containers, PodContainerDetail{Name: c.Name, Envs: c.Envs, EnvFrom: c.EnvFrom})
	}
	return p
}

// atlhyper_master_v2/aiops/core/cogroup_replicas.go
// 风险状态机开的事件按「同一组副本先后出同样的事」归组：同一个命名空间、同一个工作负载（见 replicaOwner）、同一种信号且原因相同、同一个容器名。
// 容器名按快照认（事件 Pod 里因为这个原因被结束 / 正处于这个原因的那个容器）；认不出就不归组。
// 已挂到因果源头下的事件（拓扑归并有源头）不算进来：它们之间已经有因果，不再按「先后出同样的事」另归
package core

import (
	"sort"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// replicaSignals 按副本归组的信号：容器一级的问题（才有容器名可比）
var replicaSignals = map[string]bool{aiops.SignalContainerCrash: true, aiops.SignalRestarts: true}

// replicaRule 状态机开的一起事件的副本组规则；不是容器一级的问题、认不出 Pod 或容器名时为空串
func (e *engine) replicaRule(t aiops.IncidentTransition, risk *aiops.SubjectRisk) string {
	problem := t.Problem
	if problem == nil {
		problem = incident.ProblemOf(risk)
	}
	if problem == nil || !replicaSignals[problem.Signal] || e.store == nil {
		return ""
	}
	pod := incidentPod(t)
	if pod == "" {
		return ""
	}
	snap, err := e.store.GetSnapshot(t.ClusterID)
	if err != nil || snap == nil {
		return ""
	}
	ns, _, name := aiops.SplitEntityKey(pod)
	return cogroup.ReplicaRule(ns, replicaOwner(snap, t.SubjectKey, ns, name), problem.Signal, problem.Reason, containerWith(snap, ns, name, problem.Reason))
}

// replicaOwner 这个 Pod 是谁的副本：主体是工作负载时就是它（几个副本本来就在同一起里，别的工作负载不会混进来）；
// 主体就是 Pod（由自定义资源管着的，一个副本一个主体，管它们的资源也常是一个副本一个）时按管它的资源的种类；没有人管的为空串
func replicaOwner(snap *cluster.ClusterSnapshot, subjectKey, ns, pod string) string {
	if _, typ, _ := aiops.SplitEntityKey(subjectKey); typ != "pod" {
		return subjectKey
	}
	for i := range snap.Pods {
		if s := &snap.Pods[i].Summary; s.Namespace == ns && s.Name == pod {
			return s.OwnerKind
		}
	}
	return ""
}

// incidentPod 事件的 Pod：根因是 Pod 时取它，否则取主体（主体是 Pod 时），再否则取第一个 Pod 成员
func incidentPod(t aiops.IncidentTransition) string {
	for _, key := range append([]string{t.RootCause, t.SubjectKey}, t.Members...) {
		if _, typ, _ := aiops.SplitEntityKey(key); typ == "pod" {
			return key
		}
	}
	return ""
}

// containerWith Pod 里因为这个原因被结束过 / 正处于这个原因的容器（多个时按名字取第一个）；原因为空或都对不上、
// 而 Pod 只有一个容器时就是它；认不出为空串
func containerWith(snap *cluster.ClusterSnapshot, ns, name, reason string) string {
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if p.Summary.Namespace != ns || p.Summary.Name != name {
			continue
		}
		var hits []string
		for _, c := range p.Containers {
			if reason != "" && (c.LastTerminationReason == reason || c.StateReason == reason) {
				hits = append(hits, c.Name)
			}
		}
		if len(hits) > 0 {
			sort.Strings(hits)
			return hits[0]
		}
		if len(p.Containers) == 1 {
			return p.Containers[0].Name
		}
		return ""
	}
	return ""
}

// hasCausalRoot 这起事件现在挂在某个因果源头下（拓扑归并）
func (s *linkState) hasCausalRoot(clusterID, incidentID string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	link, ok := s.current[clusterID][incidentID]
	return ok && link.RootIncidentID != ""
}

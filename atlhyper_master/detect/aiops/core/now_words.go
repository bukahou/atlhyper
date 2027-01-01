// now_words.go 要告诉人的那次变化，补上「现在怎样」：还有几个副本能用、入口背后是谁坏了、错误日志是谁打的

package core

import (
	"slices"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// loggedServices 集群错误日志那一条最多写几个服务
const loggedServices = 3

// opensOrWorsens 这次变化说的是坏了、又坏了、更坏了：要写现在怎样
func opensOrWorsens(kind aiops.TransitionKind) bool {
	switch kind {
	case aiops.TransitionCreated, aiops.TransitionRecurred, aiops.TransitionSeverityRaised, aiops.TransitionEscalated, aiops.TransitionExpectedOverdue, aiops.TransitionStillDown:
		return true
	}
	return false
}

// describeNow 补上现在怎样；读不到快照、不是坏了的变化不动
func (e *engine) describeNow(t *aiops.IncidentTransition) {
	if !opensOrWorsens(t.Kind) {
		return
	}
	snap := e.snapshotOf(t.ClusterID)
	if snap == nil {
		return
	}
	t.Serving = servingOf(t.SubjectKey, snap)
	if d := t.Detector; d != nil && model.DetectorKey(d.Key) == model.DetectorProbeUnreachable {
		t.Behind = e.behind.downBehind(t.ClusterID, e.corr.GetGraph(t.ClusterID), snap, t.SubjectKey)
	}
	if p := t.Problem; p != nil && p.Signal == aiops.SignalLogErrors && aiops.IsClusterLogs(t.SubjectKey) {
		withServices := *p
		withServices.LogServices = loudestServices(snap)
		t.Problem = &withServices
	}
}

// servingNow 主体是工作负载：现在要几个副本、能用的几个；别的主体、没采到为 nil
func (e *engine) servingNow(clusterID, subjectKey string) *aiops.WorkloadReplicas {
	if snap := e.snapshotOf(clusterID); snap != nil {
		return servingOf(subjectKey, snap)
	}
	return nil
}

// behindSteps 入口背后顺着调用最多往下看几层
const behindSteps = 4

// downBehind 这个对外入口背后（路由指着的服务，与它们往下调用的）里，一个能接请求的副本都没有的工作负载，取最近的；人缩到 0 的不算坏
func (b *behindServices) downBehind(clusterID string, graph *aiops.DependencyGraph, snap *cluster.ClusterSnapshot, entry string) *aiops.EntryBehind {
	if graph == nil {
		return nil
	}
	next := map[string][]string{}
	for _, edge := range graph.Edges {
		if edge.Type == "calls" || edge.Type == "routes_to" && edge.From == entry {
			next[edge.From] = append(next[edge.From], edge.To)
		}
	}
	layer, seen := next[entry], map[string]bool{}
	for step := 0; step <= behindSteps && len(layer) > 0; step++ {
		var below []string
		for _, service := range layer {
			if seen[service] {
				continue
			}
			seen[service] = true
			for _, workload := range b.workloadsOf(clusterID, service) {
				if replicas, ok := aiops.FreshWorkloadReplicas(workload, snap); ok && replicas.Desired > 0 && replicas.Available == 0 {
					return &aiops.EntryBehind{Subject: workload, Desired: replicas.Desired}
				}
			}
			below = append(below, next[service]...)
		}
		slices.Sort(below)
		layer = below
	}
	return nil
}

// servicesOf 这个工作负载在哪几个服务背后
func (b *behindServices) servicesOf(clusterID, workload string) (services []string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	for service, one := range b.clusters[clusterID] {
		if slices.Contains(one.workloads, workload) {
			services = append(services, service)
		}
	}
	return services
}

// workloadsOf 这个服务最近一次有 Pod 时，它们属于哪几个工作负载
func (b *behindServices) workloadsOf(clusterID, service string) []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	if one := b.clusters[clusterID][service]; one != nil {
		return slices.Clone(one.workloads)
	}
	return nil
}

// mostlyOne 一个服务占到这么多，就只写它一个
const mostlyOne = 0.6

// loudestServices 错误日志最多的几个服务
func loudestServices(snap *cluster.ClusterSnapshot) (names []string) {
	if snap.OTel == nil || snap.OTel.LogsSummary == nil {
		return nil
	}
	all := int64(0)
	for _, s := range snap.OTel.LogsSummary.ServiceErrors {
		all += s.Count
	}
	if rows := snap.OTel.LogsSummary.ServiceErrors; len(rows) > 0 && float64(rows[0].Count) >= mostlyOne*float64(all) {
		return []string{rows[0].Service}
	}
	for _, s := range snap.OTel.LogsSummary.ServiceErrors[:min(len(snap.OTel.LogsSummary.ServiceErrors), loggedServices)] {
		names = append(names, s.Service)
	}
	return names
}

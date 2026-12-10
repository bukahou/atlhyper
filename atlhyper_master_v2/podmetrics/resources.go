package podmetrics

import (
	"sort"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// containerResources 一个容器的申请量与上限（K8s 原样的写法，如 "500m"、"512Mi"）
type containerResources struct {
	requests, limits map[string]string
}

// totals 整个 Pod 的申请量与上限 = 各容器之和；有容器没设时算不出，返回 nil（与资源列表算占比的规则一致）
func totals(cs []containerResources, metric string) (request, limit *float64) {
	resource, parse := "memory", func(s string) float64 { return float64(model_v3.ParseMemory(s)) }
	if metric == metrics.PodMetricCPU {
		resource, parse = "cpu", func(s string) float64 { return float64(model_v3.ParseCPU(s)) / 1000 }
	}
	sum := func(pick func(containerResources) map[string]string) *float64 {
		if len(cs) == 0 {
			return nil
		}
		total := 0.0
		for _, c := range cs {
			v := parse(pick(c)[resource])
			if v <= 0 {
				return nil
			}
			total += v
		}
		return &total
	}
	return sum(func(c containerResources) map[string]string { return c.requests }), sum(func(c containerResources) map[string]string { return c.limits })
}

func podContainers(p *cluster.Pod) []containerResources {
	out := make([]containerResources, 0, len(p.Containers))
	for _, c := range p.Containers {
		out = append(out, containerResources{c.Requests, c.Limits})
	}
	return out
}

func templateContainers(t *cluster.PodTemplate) []containerResources {
	out := make([]containerResources, 0, len(t.Containers))
	for _, c := range t.Containers {
		out = append(out, containerResources{c.Requests, c.Limits})
	}
	return out
}

// workloadKinds 路径里的工作负载类型（小写）
var workloadKinds = map[string]bool{"deployment": true, "statefulset": true, "daemonset": true}

// workloadOf 快照里的工作负载：名下 Pod 的起名规则与 Pod 模板。没有时 found = false
func workloadOf(snap *cluster.ClusterSnapshot, namespace, kind, name string) (owners []metrics.PodOwner, tpl *cluster.PodTemplate, found bool) {
	if snap == nil {
		return nil, nil, false
	}
	switch kind {
	case "deployment":
		for i := range snap.Deployments {
			if d := &snap.Deployments[i]; d.Summary.Namespace == namespace && d.Summary.Name == name {
				return replicaSetOwners(snap, namespace, name), &d.Template, true
			}
		}
	case "statefulset":
		for i := range snap.StatefulSets {
			if s := &snap.StatefulSets[i]; s.Summary.Namespace == namespace && s.Summary.Name == name {
				return []metrics.PodOwner{{Name: name, Ordinal: true}}, &s.Template, true
			}
		}
	case "daemonset":
		for i := range snap.DaemonSets {
			if d := &snap.DaemonSets[i]; d.Summary.Namespace == namespace && d.Summary.Name == name {
				return []metrics.PodOwner{{Name: name}}, &d.Template, true
			}
		}
	}
	return nil, nil, false
}

// replicaSetOwners Deployment 名下的 ReplicaSet（含旧版本留下的，发布前的 Pod 也算进去），新的在前，最多 MaxPodOwners 个
func replicaSetOwners(snap *cluster.ClusterSnapshot, namespace, deployment string) []metrics.PodOwner {
	var rs []*cluster.ReplicaSet
	for i := range snap.ReplicaSets {
		if r := &snap.ReplicaSets[i]; r.Namespace == namespace && r.OwnerKind == "Deployment" && r.OwnerName == deployment {
			rs = append(rs, r)
		}
	}
	sort.SliceStable(rs, func(i, j int) bool { return rs[i].CreatedAt.After(rs[j].CreatedAt) })
	out := make([]metrics.PodOwner, 0, len(rs))
	for _, r := range rs {
		if len(out) == maxOwners {
			break
		}
		out = append(out, metrics.PodOwner{Name: r.Name})
	}
	return out
}

// atlhyper_master_v2/service/query/service_workload.go
// 服务详情里 K8s 那一侧：背后的工作负载、它名下对象的事件、Pod 的用量
package query

import (
	"slices"
	"sort"
	"strings"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/atlhyper_master_v2/model/convert"
	"AtlHyper/model_v3/cluster"
)

// serviceWorkload 服务的工作负载（按 serviceresolve.Resolver.ResolveService 认，链路名与 K8s 名不同也对得上），
// 以及它名下对象的名字（取事件用：自己、ReplicaSet、Pod）；认不出时都为 nil
func serviceWorkload(snap *cluster.ClusterSnapshot, target serviceresolve.ServiceTarget) (*model.ServiceWorkload, map[string]bool) {
	ns := target.K8sNamespace // 工作负载在落点的 K8s 命名空间里
	k8sKind, name := target.Kind, target.Workload
	var kind string
	var tpl *cluster.PodTemplate
	var counts convert.WorkloadCounts
	switch k8sKind {
	case "Deployment":
		for i := range snap.Deployments {
			if d := &snap.Deployments[i]; d.Summary.Namespace == ns && d.Summary.Name == name {
				kind, tpl, counts = "deployment", &d.Template, convert.DeploymentCounts(d)
			}
		}
	case "StatefulSet":
		for i := range snap.StatefulSets {
			if s := &snap.StatefulSets[i]; s.Summary.Namespace == ns && s.Summary.Name == name {
				kind, tpl, counts = "statefulset", &s.Template, convert.StatefulSetCounts(s)
			}
		}
	case "DaemonSet":
		for i := range snap.DaemonSets {
			if d := &snap.DaemonSets[i]; d.Summary.Namespace == ns && d.Summary.Name == name {
				kind, tpl, counts = "daemonset", &d.Template, convert.DaemonSetCounts(d)
			}
		}
	}
	if kind == "" {
		return nil, nil
	}
	wl := &model.ServiceWorkload{Kind: kind, Name: name, Entity: aiops.EntityKey(ns, kind, name), Ready: counts.Ready, Desired: counts.Desired, Containers: []model.ServiceContainerSpec{}, ConfigMaps: []string{}}
	cms := map[string]bool{}
	for i, c := range tpl.LongRunning() {
		envs := make([]model.DetailEnv, 0, len(c.Envs))
		for _, e := range c.Envs {
			envs = append(envs, model.DetailEnv{Name: e.Name, Value: e.Value, ValueFrom: e.ValueFrom, Withheld: e.Withheld})
		}
		for _, e := range c.Envs {
			// Agent 把引用写成「configmap:<名字>」
			if cm, ok := strings.CutPrefix(e.ValueFrom, "configmap:"); ok {
				cms[cm] = true
			}
		}
		// envFrom 整份引用的 ConfigMap：每个键（加上前缀）一个环境变量，值来自它（键取快照里的 ConfigMap；找不到时只记来源）。
		// Secret 的键名只给能看 Secret 的人：只记 Secret 的名字，不展开
		secrets := []string{}
		for _, src := range c.EnvFrom {
			if src.Kind == cluster.EnvFromSecret && !slices.Contains(secrets, src.Name) {
				secrets = append(secrets, src.Name)
			}
			if src.Kind != cluster.EnvFromConfigMap {
				continue
			}
			cms[src.Name] = true
			for _, key := range configMapKeys(snap, ns, src.Name) {
				envs = append(envs, model.DetailEnv{Name: src.Prefix + key, ValueFrom: "configmap:" + src.Name})
			}
		}
		wl.Containers = append(wl.Containers, model.ServiceContainerSpec{Name: c.Name, Image: c.Image, Sidecar: i >= len(tpl.Containers),
			CPURequest: c.Requests["cpu"], CPULimit: c.Limits["cpu"], MemoryRequest: c.Requests["memory"], MemoryLimit: c.Limits["memory"], Envs: envs, EnvFromSecrets: secrets})
		wl.EnvCount += len(envs)
	}
	for _, v := range tpl.Volumes {
		if v.Type == "ConfigMap" && v.Source != "" {
			cms[v.Source] = true
		}
	}
	for cm := range cms {
		wl.ConfigMaps = append(wl.ConfigMaps, cm)
	}
	sort.Strings(wl.ConfigMaps)

	refs := map[string]bool{k8sKind + "/" + name: true}
	pods, replicaSets := serviceresolve.Of(snap).PodsOwnedBy(ns, k8sKind, name)
	for _, rs := range replicaSets {
		refs["ReplicaSet/"+rs] = true
	}
	for _, p := range pods {
		refs["Pod/"+p.Summary.Name] = true
	}
	return wl, refs
}

// configMapKeys 快照里这个 ConfigMap 的键（按名字排）；找不到时为 nil
func configMapKeys(snap *cluster.ClusterSnapshot, ns, name string) []string {
	for i := range snap.ConfigMaps {
		if c := &snap.ConfigMaps[i]; c.Namespace == ns && c.Name == name {
			keys := slices.Clone(c.DataKeys)
			sort.Strings(keys)
			return keys
		}
	}
	return nil
}

// eventsAbout 涉及这些对象的事件，新的在前
func eventsAbout(events []cluster.Event, ns string, refs map[string]bool) []cluster.Event {
	out := []cluster.Event{}
	for _, e := range events {
		if e.InvolvedObject.Namespace == ns && refs[e.InvolvedObject.Kind+"/"+e.InvolvedObject.Name] {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].LastTimestamp.After(out[j].LastTimestamp) })
	return out
}

// serviceUsage 这个服务的 Pod 里 CPU、内存现在占上限最高的那个（convert.PodUsage：每个容器都设了上限、有用量读数才算）
func serviceUsage(pods []*cluster.Pod) model.ServiceUsage {
	out := model.ServiceUsage{TightPct: model.DefaultCapacityParams().TightRatio * 100}
	for _, p := range pods {
		u := convert.PodUsage(p)
		if v := u.CPULimitPct; v != nil && (out.CPU == nil || *v > out.CPU.Pct) {
			out.CPU = &model.ServiceUsageTop{Pod: p.Summary.Name, Pct: *v}
		}
		if v := u.MemoryLimitPct; v != nil && (out.Memory == nil || *v > out.Memory.Pct) {
			out.Memory = &model.ServiceUsageTop{Pod: p.Summary.Name, Pct: *v}
		}
	}
	return out
}

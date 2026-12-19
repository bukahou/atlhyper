package codelocate

import (
	"sort"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// ServiceID 一个服务的身份：（服务命名空间，服务名，环境）。环境空串 = 没报环境
type ServiceID struct {
	Namespace, Name, Environment string
}

// SeenServices 这个集群里见过的服务：最近的服务清单、7 天里见过的服务环境、服务与工作负载的对应、接入体检查过的，任一处有就算
// （与「见没见过这个服务」同一份口径）。按命名空间、服务名、环境排序
func SeenServices(snap *cluster.ClusterSnapshot) []ServiceID {
	if snap == nil || snap.OTel == nil {
		return []ServiceID{}
	}
	seen := map[ServiceID]bool{}
	add := func(ns, name, env string) {
		if name != "" {
			seen[ServiceID{ns, name, env}] = true
		}
	}
	o := snap.OTel
	for _, s := range o.APMServices {
		add(s.Namespace, s.Name, s.Environment)
	}
	for _, k := range o.KnownServiceEnvs {
		add(k.Namespace, k.Name, k.Environment)
	}
	for _, w := range o.ServiceWorkloads {
		add(w.Namespace, w.Service, w.Environment)
	}
	if o.Conformance != nil {
		for _, c := range o.Conformance.Services {
			add(c.Namespace, c.Name, c.Environment)
		}
	}
	out := make([]ServiceID, 0, len(seen))
	for id := range seen {
		out = append(out, id)
	}
	sort.Slice(out, func(i, j int) bool { return lessID(out[i], out[j]) })
	return out
}

func lessID(a, b ServiceID) bool {
	if a.Namespace != b.Namespace {
		return a.Namespace < b.Namespace
	}
	if a.Name != b.Name {
		return a.Name < b.Name
	}
	return a.Environment < b.Environment
}

// conformanceOf 接入体检里这个服务的那一份；旧版 Agent、还没查完、没查到时为 nil
func conformanceOf(snap *cluster.ClusterSnapshot, id ServiceID) *apm.ServiceConformance {
	if snap == nil || snap.OTel == nil || snap.OTel.Conformance == nil {
		return nil
	}
	for i := range snap.OTel.Conformance.Services {
		c := &snap.OTel.Conformance.Services[i]
		if c.Namespace == id.Namespace && c.Name == id.Name && c.Environment == id.Environment {
			return c
		}
	}
	return nil
}

// containersOf 数据带的容器名（接入体检取到的 k8s.container.name）；不知道时为 nil
func containersOf(c *apm.ServiceConformance) []string {
	if c == nil {
		return nil
	}
	return c.Containers
}

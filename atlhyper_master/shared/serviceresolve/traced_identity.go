package serviceresolve

import (
	"slices"
	"sort"

	"AtlHyper/model_v3/apm"
)

// TracedService 这个服务有没有链路数据、链路里叫什么（规则见 TracedIdentityOf）；对不上任何链路里的服务时 ok = false。
// SLO 入口的 5xx 按时间的分布据此决定能不能带着时间段跳到错误页、链路页
func (s Resolver) TracedService(namespace, name string) (traced string, ok bool) {
	id, ok := s.TracedIdentityOf(namespace, name)
	return id.Name, ok
}

// TracedIdentity 链路里的一个服务身份：（命名空间，服务名，环境）；环境为空 = 没报环境或认不准哪一个
type TracedIdentity struct {
	Namespace, Name, Env string
}

// TracedIdentityOf K8s Service（K8s 命名空间、名字）在链路里是哪个服务。K8s → 链路的反查按 K8s 落点：
//  1. 链路里同名、落在这个 K8s 命名空间（或服务命名空间就是它）的服务就是它；
//  2. 否则按对应规则认出这个 K8s Service 的工作负载，链路里按对应规则落在同一个 K8s 命名空间、同一个工作负载的服务就是它
//     （几个时按 tracedPlacements.pick 挑）。
//
// 同一个（命名空间，服务名）在这里有几个环境时环境为空（认不准）。服务的命名空间与 K8s 命名空间相同时与以前按名字认的一样
func (s Resolver) TracedIdentityOf(k8sNamespace, k8sName string) (TracedIdentity, bool) {
	return s.tracedPlacements().lookup(s, k8sNamespace, k8sName)
}

// TracedServiceNames 每个 K8s Service（键「K8s 命名空间/名字」）在链路里的服务身份（规则同 TracedIdentityOf），
// 只列命名空间或名字与 K8s Service 不同的。AIOps 引擎据此把 K8s Service 的实体（选中的 Pod、入口转给它）并到链路实体上；都相同时为空
func (s Resolver) TracedServiceNames() map[string]TracedIdentity {
	out := map[string]TracedIdentity{}
	idx := s.tracedPlacements()
	if len(idx) == 0 {
		return out
	}
	for i := range s.Services {
		svc := &s.Services[i].Summary
		if id, ok := idx.lookup(s, svc.Namespace, svc.Name); ok && (id.Namespace != svc.Namespace || id.Name != svc.Name) {
			out[svc.Namespace+"/"+svc.Name] = id
		}
	}
	return out
}

// TracedServiceNamesWithoutKnownPlacement 同 TracedServiceNames，但闲下来的服务不按主控记下的见过的服务环境里的 K8s 命名空间认落点
// （只按服务清单与工作负载对应带的）。AIOps 引擎据此认出哪些合并只是因为读了记下的落点才有的
func (s Resolver) TracedServiceNamesWithoutKnownPlacement() map[string]TracedIdentity {
	return s.withoutKnownPlacement().TracedServiceNames()
}

// withoutKnownPlacement 见过的服务环境去掉 K8s 命名空间的一份浅拷贝（不改 s）；没有见过的服务环境时就是 s
func (s Resolver) withoutKnownPlacement() Resolver {
	if s.OTel == nil || len(s.OTel.KnownServiceEnvs) == 0 {
		return s
	}
	otel := *s.OTel
	otel.KnownServiceEnvs = make([]apm.KnownServiceEnv, len(s.OTel.KnownServiceEnvs))
	for i, k := range s.OTel.KnownServiceEnvs {
		k.K8sNamespace = ""
		otel.KnownServiceEnvs[i] = k
	}
	cp := *s.ClusterSnapshot
	cp.OTel = &otel
	return Of(&cp)
}

// tracedPlacement 一个链路服务按对应规则落在哪：K8s 命名空间（认不出时按服务的命名空间）与工作负载（类型/名字，认不出为空）
type tracedPlacement struct {
	id       TracedIdentity
	recent   bool // 最近 7 天见过（在最近的服务列表里的算见过）
	k8sNs    string
	workload string
}

type tracedPlacementIndex []tracedPlacement

// tracedPlacements 快照里知道的每个链路服务（服务清单、Agent 与主控记下的对应、见过的服务环境）各自的落点
func (s Resolver) tracedPlacements() tracedPlacementIndex {
	if s.placements != nil {
		return s.placements()
	}
	if s.OTel == nil {
		return nil
	}
	recent := map[TracedIdentity]bool{}
	var order []TracedIdentity
	see := func(id TracedIdentity, seen bool) {
		if id.Name == "" {
			return
		}
		if _, ok := recent[id]; !ok {
			order = append(order, id)
		}
		recent[id] = recent[id] || seen
	}
	for i := range s.OTel.APMServices {
		a := &s.OTel.APMServices[i]
		see(TracedIdentity{a.Namespace, a.Name, a.Environment}, true)
	}
	for i := range s.OTel.ServiceWorkloads {
		w := &s.OTel.ServiceWorkloads[i]
		see(TracedIdentity{w.Namespace, w.Service, w.Environment}, s.FetchedAt.IsZero() || s.FetchedAt.Sub(w.LastSeen) <= apm.ServiceWorkloadWindow)
	}
	for i := range s.OTel.KnownServiceEnvs {
		k := &s.OTel.KnownServiceEnvs[i]
		see(TracedIdentity{k.Namespace, k.Name, k.Environment}, true)
	}
	out := make(tracedPlacementIndex, 0, len(order))
	for _, id := range order {
		env := id.Env
		t := s.ResolveServiceEnv(id.Namespace, id.Name, &env)
		k8sNs := t.K8sNamespace
		if k8sNs == "" {
			k8sNs = id.Namespace
		}
		out = append(out, tracedPlacement{id: id, recent: recent[id], k8sNs: k8sNs, workload: t.WorkloadKey()})
	}
	return out
}

// lookup 见 TracedIdentityOf
func (idx tracedPlacementIndex) lookup(s Resolver, k8sNamespace, k8sName string) (TracedIdentity, bool) {
	var same []tracedPlacement
	for _, p := range idx {
		if p.id.Name == k8sName && (p.k8sNs == k8sNamespace || p.id.Namespace == k8sNamespace) {
			same = append(same, p)
		}
	}
	if len(same) > 0 {
		return pickTraced(same), true
	}
	if len(idx) == 0 {
		return TracedIdentity{}, false
	}
	k := s.ResolveService(k8sNamespace, k8sName).WorkloadKey()
	if k == "" {
		return TracedIdentity{}, false
	}
	var hits []tracedPlacement
	for _, p := range idx {
		if p.k8sNs == k8sNamespace && p.workload == k {
			hits = append(hits, p)
		}
	}
	if len(hits) == 0 {
		return TracedIdentity{}, false
	}
	return pickTraced(hits), true
}

// pickTraced 几个链路服务都对得上时挑一个：最近 7 天见过的优先（改名前的旧名字不会一直占着），再按名字、命名空间的字母序
// （几个名字同时在用时结果稳定，不随谁更晚来回换）；挑中的（命名空间，服务名）在这里有几个环境时环境为空
func pickTraced(cands []tracedPlacement) TracedIdentity {
	best := cands[0]
	for _, c := range cands[1:] {
		if c.recent && !best.recent || c.recent == best.recent && (c.id.Name < best.id.Name || c.id.Name == best.id.Name && c.id.Namespace < best.id.Namespace) {
			best = c
		}
	}
	id := best.id
	for _, c := range cands {
		if c.id.Namespace == id.Namespace && c.id.Name == id.Name && c.id.Env != id.Env {
			id.Env = ""
			break
		}
	}
	return id
}

// TracedIdentitiesOf 这个工作负载（K8s 命名空间、类型、名字）在链路里是哪些服务：对应规则的反向，按 K8s 落点——
// 链路服务（tracedPlacements 列的）按对应规则落在这个 K8s 命名空间、这个工作负载上的；服务的命名空间可以与 K8s 命名空间不同。
// 同一个（命名空间，服务名）有几个环境时合成一个、环境为空（认不准，与 TracedIdentityOf 同一条）；按命名空间、服务名排序；认不出时为空。
// 方案按它找改动对象的服务指标，发布时按它记下背后各服务平时的范围
func (s Resolver) TracedIdentitiesOf(k8sNamespace, kind, workload string) []TracedIdentity {
	want := ServiceTarget{Kind: kind, Workload: workload}.WorkloadKey()
	var out []TracedIdentity
	for _, p := range s.tracedPlacements() {
		if p.k8sNs != k8sNamespace || p.workload != want {
			continue
		}
		i := slices.IndexFunc(out, func(id TracedIdentity) bool { return id.Namespace == p.id.Namespace && id.Name == p.id.Name })
		switch {
		case i < 0:
			out = append(out, p.id)
		case out[i].Env != p.id.Env:
			out[i].Env = ""
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Namespace != out[j].Namespace {
			return out[i].Namespace < out[j].Namespace
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// tracedRecency 这个命名空间里链路的服务名（最近的服务列表，加上 Agent 与 Master 记下的对应里的）→ 最近 7 天见过没有
func (s Resolver) tracedRecency(namespace string) map[string]bool {
	out := map[string]bool{}
	if s.OTel == nil {
		return out
	}
	for i := range s.OTel.ServiceWorkloads {
		w := &s.OTel.ServiceWorkloads[i]
		if w.Namespace == namespace {
			seen := s.FetchedAt.IsZero() || s.FetchedAt.Sub(w.LastSeen) <= apm.ServiceWorkloadWindow
			out[w.Service] = out[w.Service] || seen
		}
	}
	for i := range s.OTel.APMServices {
		if a := &s.OTel.APMServices[i]; a.Namespace == namespace {
			out[a.Name] = true
		}
	}
	return out
}

// BackendKeysOf 路由里这个服务可能写成的后端（namespace/K8s Service 名，与 HostRoute.Backends 同一格式），排序：
// 它自己的名字，加上按对应规则与它是同一个服务的 K8s Service
func (s Resolver) BackendKeysOf(namespace, name string) []string {
	t := s.ResolveService(namespace, name)
	k8sNs := t.K8sNamespace // 后端写的是 K8s Service：在服务的 K8s 落点里找（认不出落点时按服务的命名空间，与以前一样）
	if k8sNs == "" {
		k8sNs = namespace
	}
	keys := []string{k8sNs + "/" + name}
	k := t.ObjectKey() // 按完整的对象身份比：K8s Service 名按对应规则可能落到别的 K8s 命名空间里同名的工作负载
	for i := range s.Services {
		svc := &s.Services[i].Summary
		if svc.Namespace != k8sNs || svc.Name == name || k == "" {
			continue
		}
		if s.ResolveService(k8sNs, svc.Name).ObjectKey() == k {
			keys = append(keys, k8sNs+"/"+svc.Name)
		}
	}
	sort.Strings(keys)
	return keys
}

// SeenInTraces 链路里有没有这个服务：在最近的服务列表里，或在 Agent 与 Master 记下的对应里
func (s Resolver) SeenInTraces(namespace, name string) bool {
	_, ok := s.tracedRecency(namespace)[name]
	return ok
}

// KnownInTraces 同 SeenInTraces，另认主控记下的见过的服务环境（TracedIdentityOf 反查的范围与它相同）
func (s Resolver) KnownInTraces(namespace, name string) bool {
	return s.SeenInTraces(namespace, name) || s.OTel != nil && slices.ContainsFunc(s.OTel.KnownServiceEnvs, func(k apm.KnownServiceEnv) bool {
		return k.Namespace == namespace && k.Name == name
	})
}

// ServiceNamed 按名字查一个服务（链路里的服务名，或 K8s Service 名）时查的是链路里的哪一个：
// 本来就是链路里的服务时是它自己，环境为空（要不要先选环境由调用方定）；否则按 TracedIdentityOf 反查，viaK8s 为 true。
// 都对不上时原样返回，viaK8s 为 false
func (s Resolver) ServiceNamed(namespace, name string) (id TracedIdentity, viaK8s bool) {
	if s.ClusterSnapshot == nil || s.KnownInTraces(namespace, name) {
		return TracedIdentity{Namespace: namespace, Name: name}, false
	}
	if got, ok := s.TracedIdentityOf(namespace, name); ok && (got.Namespace != namespace || got.Name != name) {
		return got, true
	}
	return TracedIdentity{Namespace: namespace, Name: name}, false
}

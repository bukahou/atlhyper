package cluster

import (
	"slices"
	"sort"

	model_v3 "AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
)

// ServiceTarget 一个服务按对应规则认到的 Pod 与工作负载
type ServiceTarget struct {
	// Pods 这个服务的 Pod；对不上、或工作负载在而 Pod 都没了（副本为 0）时为 nil
	Pods []*Pod
	// Kind 拥有这些 Pod 的工作负载类型（Deployment / StatefulSet / DaemonSet），Workload 是它在 K8s 里的名字；
	// Pod 不全属于同一个工作负载、或认不出时都为空
	Kind, Workload string
	// K8sNamespace 认到的 Pod / 工作负载所在的 K8s 命名空间（落点，与服务的命名空间是两回事）；认不出时为空
	K8sNamespace string
	// Basis 按哪一步认出的：BasisPod / BasisWorkload / BasisName；认不出为空串
	Basis string
}

// 对应规则认出 K8s 对象的依据（ServiceTarget.Basis）
const (
	BasisPod      = "pod"      // 数据带的 k8s.pod.name，按 Pod 的所有者认
	BasisWorkload = "workload" // 数据带的工作负载名（k8s.deployment.name 等）
	BasisName     = "name"     // 通用退路：同名 K8s Service 的选择器、同名工作负载
)

// WorkloadKey 「类型/名字」；认不出工作负载时为空串
func (t ServiceTarget) WorkloadKey() string {
	if t.Workload == "" {
		return ""
	}
	return t.Kind + "/" + t.Workload
}

// ObjectKey 认到的工作负载的完整身份「落点的 K8s 命名空间/类型/名字」（同一份快照里唯一）；认不出工作负载时为空串。
// 比两个服务是不是同一个工作负载用它，⛔ 不用 WorkloadKey（不带 K8s 命名空间：服务的命名空间不等于 K8s 命名空间，
// 落在不同 K8s 命名空间的同名工作负载会被认成同一个）
func (t ServiceTarget) ObjectKey() string {
	return ObjectKey(t.K8sNamespace, t.Kind, t.Workload)
}

// ObjectKey 一个 K8s 对象的完整身份「K8s 命名空间/类型/名字」；三项缺一为空串。同一份快照里比对象用它；
// 跨时间比（删掉重建的同名对象）还要比 UID（各工作负载摘要的 UID）
func ObjectKey(k8sNamespace, kind, name string) string {
	if k8sNamespace == "" || kind == "" || name == "" {
		return ""
	}
	return k8sNamespace + "/" + kind + "/" + name
}

// serviceWorkloadKinds 服务背后可能是的工作负载类型，同名查找按这个顺序
var serviceWorkloadKinds = []string{"Deployment", "StatefulSet", "DaemonSet"}

// ResolveService 一个服务（链路里的服务名，或 K8s Service 名）按对应规则认到的 Pod 与工作负载（不分环境，见 ResolveServiceEnv）
func (s *ClusterSnapshot) ResolveService(namespace, name string) ServiceTarget {
	return s.ResolveServiceEnv(namespace, name, nil)
}

// ResolveServiceEnv 一个服务按对应规则认到的 Pod 与工作负载。服务的身份是（命名空间，服务名，环境），K8s 落点另取自数据带的
// k8s.*（服务清单里这个服务的行；env 为 nil 时看全部环境的行，几行的落点不一致时不用；服务闲着时按记下的对应与见过的服务环境，
// 见 placementOf）；K8s 对象只在落点的 K8s 命名空间里找（落点只来自见过的服务环境、那里已没有它的对象时不用这个落点），
// 数据没带 K8s 命名空间时按服务的命名空间（OTel 的 K8s 属性说明：应用没另设时 service.namespace 默认取 k8s.namespace.name）。依次：
//  1. 数据带的 Pod（k8s.pod.name）：按 Pod 的所有者认工作负载（Deployment / StatefulSet / DaemonSet），最准；
//  2. 数据带的工作负载名（k8s.deployment.name、k8s.statefulset.name、k8s.daemonset.name，或 Agent 与主控记下的 Deployment）；
//  3. 通用退路：同名 K8s Service 有选择器时认它选中的 Pod（同属一个工作负载时也认出它），再看同名的 Deployment / StatefulSet / DaemonSet
//     （OTel 的说明：应用没另设时 service.name 默认取工作负载名，所以同名是标准默认值的反推）；
//  4. 都认不出：空（「没对上 K8s 对象」），⛔ 不猜。
//
// 前面某一步认出的工作负载名下没有 Pod（副本为 0）时接着看后面几步；都没有 Pod 时给出最先认出的工作负载、Pods 为 nil。
// 服务列表、依赖图、服务详情、运行时、剖析、错误、代码改动都按这一个规则认，不另写按同名找
func (s *ClusterSnapshot) ResolveServiceEnv(namespace, name string, env *string) ServiceTarget {
	p := s.placementOf(namespace, name, env)
	t := s.resolveAt(p, namespace, name)
	if p.known && t.K8sNamespace == "" {
		// 记下的 K8s 命名空间里已经没有这个服务的对象：不用这个落点，与没记下时一样按服务的命名空间认
		return s.resolveAt(servicePlacement{}, namespace, name)
	}
	return t
}

// resolveAt 按落点 p 认（规则见 ResolveServiceEnv）
func (s *ClusterSnapshot) resolveAt(p servicePlacement, namespace, name string) ServiceTarget {
	k8sNs := p.k8sNamespace
	if k8sNs == "" {
		k8sNs = namespace
	}
	var idle ServiceTarget // 认出了工作负载、但名下没有 Pod
	if p.pod != "" {
		if kind, w := s.PodWorkload(k8sNs, p.pod); w != "" {
			if pods, _ := s.PodsOwnedBy(k8sNs, kind, w); len(pods) > 0 {
				return ServiceTarget{Pods: pods, Kind: kind, Workload: w, K8sNamespace: k8sNs, Basis: BasisPod}
			}
		}
	}
	for _, wl := range p.workloads {
		if pods, _ := s.PodsOwnedBy(k8sNs, wl[0], wl[1]); len(pods) > 0 {
			return ServiceTarget{Pods: pods, Kind: wl[0], Workload: wl[1], K8sNamespace: k8sNs, Basis: BasisWorkload}
		}
		if idle.Workload == "" && s.hasWorkload(k8sNs, wl[0], wl[1]) {
			idle = ServiceTarget{Kind: wl[0], Workload: wl[1], K8sNamespace: k8sNs, Basis: BasisWorkload}
		}
	}
	for i := range s.Services {
		svc := &s.Services[i]
		if svc.Summary.Namespace == k8sNs && svc.Summary.Name == name && len(svc.Selector) > 0 {
			if pods := s.PodsSelectedBy(k8sNs, svc.Selector); len(pods) > 0 {
				kind, w := s.commonOwner(pods)
				return ServiceTarget{Pods: pods, Kind: kind, Workload: w, K8sNamespace: k8sNs, Basis: BasisName}
			}
		}
	}
	for _, kind := range serviceWorkloadKinds {
		if pods, _ := s.PodsOwnedBy(k8sNs, kind, name); len(pods) > 0 {
			return ServiceTarget{Pods: pods, Kind: kind, Workload: name, K8sNamespace: k8sNs, Basis: BasisName}
		}
		if idle.Workload == "" && s.hasWorkload(k8sNs, kind, name) {
			idle = ServiceTarget{Kind: kind, Workload: name, K8sNamespace: k8sNs, Basis: BasisName}
		}
	}
	return idle
}

// servicePlacement 数据自己带的 K8s 落点：K8s 命名空间、任一个 Pod、标的工作负载（种类、名字，按先后）
type servicePlacement struct {
	k8sNamespace string
	pod          string
	workloads    [][2]string
	// known K8s 命名空间取自主控记下的见过的服务环境（服务闲着、服务清单与工作负载对应都没有它时）
	known bool
}

// placementOf 服务清单里这个服务的行带的落点（env 为 nil 时看全部环境的行：几行的 K8s 命名空间不一致时都不认）；
// 行里没标工作负载时用 Agent 与主控记下的 Deployment（服务闲下来、不在最近的服务列表里时）；
// 服务清单与记下的对应都没有它时，用主控记下的见过的服务环境里的 K8s 命名空间（knownPlacement）
func (s *ClusterSnapshot) placementOf(namespace, name string, env *string) servicePlacement {
	var p servicePlacement
	if s.OTel == nil {
		return p
	}
	addWorkload := func(kind, w string) {
		if w == "" {
			return
		}
		for _, x := range p.workloads {
			if x == [2]string{kind, w} {
				return
			}
		}
		p.workloads = append(p.workloads, [2]string{kind, w})
	}
	conflict, listed := false, false
	for i := range s.OTel.APMServices {
		a := &s.OTel.APMServices[i]
		if a.Namespace != namespace || a.Name != name || (env != nil && a.Environment != *env) {
			continue
		}
		listed = true
		if a.K8sNamespace != "" {
			if p.k8sNamespace != "" && p.k8sNamespace != a.K8sNamespace {
				conflict = true
			}
			if p.k8sNamespace == "" {
				p.k8sNamespace, p.pod = a.K8sNamespace, a.Pod
			}
		}
		addWorkload(a.WorkloadKind, a.WorkloadName)
		addWorkload("Deployment", a.Workload)
	}
	if conflict {
		p = servicePlacement{}
	}
	if len(p.workloads) > 0 {
		return p // 最近的服务列表里标了的为准（刚改过工作负载时记下的是旧的）
	}
	// 闲下来的服务按记下的对应：给了环境时先认那个环境的行，没有再认不带环境的（应用报环境之前记下的）；
	// 落点用行里记的 K8s 命名空间（几行不一致时不用，与服务清单同一规则）
	rows := s.recordedWorkloads(namespace, name, env)
	ns := ""
	for _, w := range rows {
		if ns == "" {
			ns = w.PlacementNamespace()
		} else if ns != w.PlacementNamespace() {
			conflict = true
		}
		addWorkload("Deployment", w.Workload)
	}
	if p.k8sNamespace == "" && !conflict && ns != namespace {
		p.k8sNamespace = ns
	}
	// 服务清单与工作负载对应都没有它（闲着、采集器没标工作负载）：按主控记下的见过的服务环境里的 K8s 命名空间
	if !listed && len(rows) == 0 && !conflict {
		if k := s.knownPlacement(namespace, name, env); k != "" && k != namespace {
			p.k8sNamespace, p.known = k, true
		}
	}
	return p
}

// knownPlacement 主控记下的、最近 7 天见过的服务环境里这个服务的 K8s 命名空间：env 为 nil 时看全部行，给了环境时先认那个环境的行、
// 没有再认不带环境的（应用报环境之前记下的）；不带 K8s 命名空间的行（旧版 Agent、只见过每分钟曲线）不算；几行不一致时不认（空串）
func (s *ClusterSnapshot) knownPlacement(namespace, name string, env *string) string {
	var exact, legacy []string
	for i := range s.OTel.KnownServiceEnvs {
		k := &s.OTel.KnownServiceEnvs[i]
		if k.Namespace != namespace || k.Name != name || k.K8sNamespace == "" {
			continue
		}
		if !s.FetchedAt.IsZero() && s.FetchedAt.Sub(k.LastSeen) > apm.ServiceWorkloadWindow {
			continue // 超过 7 天没见过的不算（主控那边也是这个长度就忘）
		}
		switch {
		case env == nil || k.Environment == *env:
			exact = append(exact, k.K8sNamespace)
		case k.Environment == "":
			legacy = append(legacy, k.K8sNamespace)
		}
	}
	rows := exact
	if len(rows) == 0 {
		rows = legacy
	}
	ns := ""
	for _, r := range rows {
		if ns != "" && ns != r {
			return ""
		}
		ns = r
	}
	return ns
}

// recordedWorkloads Agent 与主控记下的这个服务的对应：env 为 nil 时全部行；给了环境时那个环境的行，没有时不带环境的行
func (s *ClusterSnapshot) recordedWorkloads(namespace, name string, env *string) []*apm.ServiceWorkload {
	var exact, legacy []*apm.ServiceWorkload
	for i := range s.OTel.ServiceWorkloads {
		w := &s.OTel.ServiceWorkloads[i]
		if w.Namespace != namespace || w.Service != name {
			continue
		}
		switch {
		case env == nil || w.Environment == *env:
			exact = append(exact, w)
		case w.Environment == "":
			legacy = append(legacy, w)
		}
	}
	if len(exact) > 0 {
		return exact
	}
	return legacy
}

// ServicePods 一个服务有哪些 Pod（按 ResolveService 的规则）；都对不上时为 nil（不知道）
func (s *ClusterSnapshot) ServicePods(namespace, name string) []*Pod {
	return s.ResolveService(namespace, name).Pods
}

// SameService 同一命名空间里两个服务名是不是同一个服务：名字相同，或按对应规则认到同一个工作负载（落点的 K8s 命名空间、
// 类型、名字都相同，见 ObjectKey）
func (s *ClusterSnapshot) SameService(namespace, a, b string) bool {
	if a == b {
		return true
	}
	ka := s.ResolveService(namespace, a).ObjectKey()
	return ka != "" && ka == s.ResolveService(namespace, b).ObjectKey()
}

// TracedService 这个服务有没有链路数据、链路里叫什么（规则见 TracedIdentityOf）；对不上任何链路里的服务时 ok = false。
// SLO 入口的 5xx 按时间的分布据此决定能不能带着时间段跳到错误页、链路页
func (s *ClusterSnapshot) TracedService(namespace, name string) (traced string, ok bool) {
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
func (s *ClusterSnapshot) TracedIdentityOf(k8sNamespace, k8sName string) (TracedIdentity, bool) {
	return s.tracedPlacements().lookup(s, k8sNamespace, k8sName)
}

// TracedServiceNames 每个 K8s Service（键「K8s 命名空间/名字」）在链路里的服务身份（规则同 TracedIdentityOf），
// 只列命名空间或名字与 K8s Service 不同的。AIOps 引擎据此把 K8s Service 的实体（选中的 Pod、入口转给它）并到链路实体上；都相同时为空
func (s *ClusterSnapshot) TracedServiceNames() map[string]TracedIdentity {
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
func (s *ClusterSnapshot) TracedServiceNamesWithoutKnownPlacement() map[string]TracedIdentity {
	return s.withoutKnownPlacement().TracedServiceNames()
}

// withoutKnownPlacement 见过的服务环境去掉 K8s 命名空间的一份浅拷贝（不改 s）；没有见过的服务环境时就是 s
func (s *ClusterSnapshot) withoutKnownPlacement() *ClusterSnapshot {
	if s.OTel == nil || len(s.OTel.KnownServiceEnvs) == 0 {
		return s
	}
	otel := *s.OTel
	otel.KnownServiceEnvs = make([]apm.KnownServiceEnv, len(s.OTel.KnownServiceEnvs))
	for i, k := range s.OTel.KnownServiceEnvs {
		k.K8sNamespace = ""
		otel.KnownServiceEnvs[i] = k
	}
	cp := *s
	cp.OTel = &otel
	return &cp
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
func (s *ClusterSnapshot) tracedPlacements() tracedPlacementIndex {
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
func (idx tracedPlacementIndex) lookup(s *ClusterSnapshot, k8sNamespace, k8sName string) (TracedIdentity, bool) {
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
func (s *ClusterSnapshot) TracedIdentitiesOf(k8sNamespace, kind, workload string) []TracedIdentity {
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
func (s *ClusterSnapshot) tracedRecency(namespace string) map[string]bool {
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
func (s *ClusterSnapshot) BackendKeysOf(namespace, name string) []string {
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
func (s *ClusterSnapshot) SeenInTraces(namespace, name string) bool {
	_, ok := s.tracedRecency(namespace)[name]
	return ok
}

// hasWorkload 快照里有没有这个工作负载
func (s *ClusterSnapshot) hasWorkload(namespace, kind, name string) bool {
	switch kind {
	case "Deployment":
		for i := range s.Deployments {
			if d := &s.Deployments[i].Summary; d.Namespace == namespace && d.Name == name {
				return true
			}
		}
	case "StatefulSet":
		for i := range s.StatefulSets {
			if d := &s.StatefulSets[i].Summary; d.Namespace == namespace && d.Name == name {
				return true
			}
		}
	case "DaemonSet":
		for i := range s.DaemonSets {
			if d := &s.DaemonSets[i].Summary; d.Namespace == namespace && d.Name == name {
				return true
			}
		}
	}
	return false
}

// SelectedWorkloadKey K8s Service 选中的 Pod 同属的工作负载（「类型/名字」，与 ServiceTarget.WorkloadKey 同一写法），只看 K8s：
// 同命名空间、标签满足选择器的 Pod（PodsSelectedBy）的所有者。没有选择器、没选中 Pod、Pod 不全属于一个工作负载时为空串
func (s *ClusterSnapshot) SelectedWorkloadKey(svc *Service) string {
	kind, name := s.commonOwner(s.PodsSelectedBy(svc.Summary.Namespace, svc.Selector))
	return ServiceTarget{Kind: kind, Workload: name}.WorkloadKey()
}

// commonOwner 这些 Pod 同属的工作负载（ReplicaSet 换成它的 Deployment）；不全相同或认不出时为空
func (s *ClusterSnapshot) commonOwner(pods []*Pod) (kind, name string) {
	for i, p := range pods {
		k, n := s.podWorkload(p)
		if n == "" || (i > 0 && (k != kind || n != name)) {
			return "", ""
		}
		kind, name = k, n
	}
	return kind, name
}

// PodWorkload 一个 Pod 所属的 Deployment / StatefulSet / DaemonSet（ReplicaSet 换成它的 Deployment）；
// 快照里没有这个 Pod 或不属于这三类时为空
func (s *ClusterSnapshot) PodWorkload(namespace, name string) (kind, workload string) {
	for i := range s.Pods {
		if p := &s.Pods[i]; p.Summary.Namespace == namespace && p.Summary.Name == name {
			return s.podWorkload(p)
		}
	}
	return "", ""
}

// podWorkload Pod 所属的 Deployment / StatefulSet / DaemonSet；不属于这三类时为空
func (s *ClusterSnapshot) podWorkload(p *Pod) (kind, name string) {
	switch p.Summary.OwnerKind {
	case "ReplicaSet":
		for i := range s.ReplicaSets {
			if rs := &s.ReplicaSets[i]; rs.Namespace == p.Summary.Namespace && rs.Name == p.Summary.OwnerName && rs.OwnerKind == "Deployment" {
				return "Deployment", rs.OwnerName
			}
		}
	case "StatefulSet", "DaemonSet":
		return p.Summary.OwnerKind, p.Summary.OwnerName
	}
	return "", ""
}

// PodsOwnedBy 工作负载名下的 Pod 与（Deployment 的）ReplicaSet 名字。
// Deployment 的 Pod 属于它的 ReplicaSet，要经 ReplicaSet 找；StatefulSet / DaemonSet / Job 直接看 Pod 的所有者。
func (s *ClusterSnapshot) PodsOwnedBy(namespace, ownerKind, owner string) (pods []*Pod, replicaSets []string) {
	rs := map[string]bool{}
	if ownerKind == "Deployment" {
		for i := range s.ReplicaSets {
			r := &s.ReplicaSets[i]
			if r.Namespace == namespace && r.OwnerKind == "Deployment" && r.OwnerName == owner {
				rs[r.Name] = true
				replicaSets = append(replicaSets, r.Name)
			}
		}
	}
	for i := range s.Pods {
		p := &s.Pods[i]
		if p.Summary.Namespace != namespace {
			continue
		}
		if (p.Summary.OwnerKind == ownerKind && p.Summary.OwnerName == owner) || (p.Summary.OwnerKind == "ReplicaSet" && rs[p.Summary.OwnerName]) {
			pods = append(pods, p)
		}
	}
	return pods, replicaSets
}

// PodsSelectedBy 同命名空间里标签满足选择器的 Pod（Service 认 Pod 的规则，见 SelectorMatches）；选择器为空时返回 nil：没有选择器的 Service 不指向 Pod
func (s *ClusterSnapshot) PodsSelectedBy(namespace string, selector map[string]string) []*Pod {
	if len(selector) == 0 {
		return nil
	}
	var out []*Pod
	for i := range s.Pods {
		p := &s.Pods[i]
		if p.Summary.Namespace == namespace && SelectorMatches(selector, p.Labels) {
			out = append(out, p)
		}
	}
	return out
}

// SelectorMatches Service 选择器是否选中这组标签（Service 认 Pod 的唯一规则）：与 K8s 的等值选择器相同，
// 每一项都要求标签里有这个键且值相等，要求的值是空串时也必须有这个键；
// 空选择器不选任何标签（ServiceSpec：没有选择器的 Service 由外部维护端点，不指向 Pod）
func SelectorMatches(selector, labels map[string]string) bool {
	if len(selector) == 0 {
		return false
	}
	for k, v := range selector {
		if got, ok := labels[k]; !ok || got != v {
			return false
		}
	}
	return true
}

// SelectedBackends Service 后面的 Pod：Agent 带了 EndpointSlice 信息就照用；没带时按选择器从快照的 Pod 推出
// （与端点控制器认 Pod 的规则一致：同命名空间、标签满足选择器、没结束；就绪看 Ready 条件）。没有选择器的返回 nil
func (s *ClusterSnapshot) SelectedBackends(svc *Service) *ServiceBackends {
	if svc.Backends != nil {
		return svc.Backends
	}
	pods := s.PodsSelectedBy(svc.Summary.Namespace, svc.Selector)
	if pods == nil {
		return nil
	}
	out := &ServiceBackends{Endpoints: []BackendEndpoint{}}
	for _, p := range pods {
		if p.IsSucceeded() || p.IsFailed() {
			continue
		}
		ready := p.IsReady()
		out.Summary.Total++
		if ready {
			out.Summary.Ready++
		} else {
			out.Summary.NotReady++
		}
		out.Endpoints = append(out.Endpoints, BackendEndpoint{
			Address: p.Status.PodIP, Ready: ready, NodeName: p.Summary.NodeName,
			TargetRef: &model_v3.K8sRef{Kind: "Pod", Namespace: p.Summary.Namespace, Name: p.Summary.Name},
		})
	}
	return out
}

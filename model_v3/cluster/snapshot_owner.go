package cluster

import (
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

// serviceWorkloadKinds 服务背后可能是的工作负载类型，同名查找按这个顺序
var serviceWorkloadKinds = []string{"Deployment", "StatefulSet", "DaemonSet"}

// ResolveService 一个服务（链路里的服务名，或 K8s Service 名）按对应规则认到的 Pod 与工作负载（不分环境，见 ResolveServiceEnv）
func (s *ClusterSnapshot) ResolveService(namespace, name string) ServiceTarget {
	return s.ResolveServiceEnv(namespace, name, nil)
}

// ResolveServiceEnv 一个服务按对应规则认到的 Pod 与工作负载。服务的身份是（命名空间，服务名，环境），K8s 落点另取自数据带的
// k8s.*（服务清单里这个服务的行；env 为 nil 时看全部环境的行，几行的落点不一致时不用）；K8s 对象只在落点的 K8s 命名空间里找，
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
}

// placementOf 服务清单里这个服务的行带的落点（env 为 nil 时看全部环境的行：几行的 K8s 命名空间不一致时都不认）；
// 行里没标工作负载时用 Agent 与主控记下的 Deployment（服务闲下来、不在最近的服务列表里时）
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
	conflict := false
	for i := range s.OTel.APMServices {
		a := &s.OTel.APMServices[i]
		if a.Namespace != namespace || a.Name != name || (env != nil && a.Environment != *env) {
			continue
		}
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
	for i := range s.OTel.ServiceWorkloads {
		if w := &s.OTel.ServiceWorkloads[i]; w.Namespace == namespace && w.Service == name {
			addWorkload("Deployment", w.Workload)
		}
	}
	return p
}

// ServicePods 一个服务有哪些 Pod（按 ResolveService 的规则）；都对不上时为 nil（不知道）
func (s *ClusterSnapshot) ServicePods(namespace, name string) []*Pod {
	return s.ResolveService(namespace, name).Pods
}

// SameService 同一命名空间里两个服务名是不是同一个服务：名字相同，或按对应规则认到同一个工作负载
func (s *ClusterSnapshot) SameService(namespace, a, b string) bool {
	if a == b {
		return true
	}
	ka := s.ResolveService(namespace, a).WorkloadKey()
	return ka != "" && ka == s.ResolveService(namespace, b).WorkloadKey()
}

// TracedName 这个服务在链路里的名字：链路里有同名的、或都对不上时原样返回；
// 链路里的某个服务与它按对应规则是同一个服务时给那个链路名（几个都对得上时按 tracedIndex.pick 挑）。
// 服务页、SLO「看 <服务>」按它指向带链路数据的那一页；AIOps 引擎按它把 K8s Service 的实体并到链路名的实体上
func (s *ClusterSnapshot) TracedName(namespace, name string) string {
	if traced, ok := s.TracedService(namespace, name); ok {
		return traced
	}
	return name
}

// TracedService 这个服务有没有链路数据、链路里叫什么（规则同 TracedName）；对不上任何链路里的服务时 ok = false。
// SLO 入口的 5xx 按时间的分布据此决定能不能带着时间段跳到错误页、链路页
func (s *ClusterSnapshot) TracedService(namespace, name string) (traced string, ok bool) {
	recent := s.tracedRecency(namespace)
	if _, ok := recent[name]; ok {
		return name, true
	}
	k := s.ResolveService(namespace, name).WorkloadKey()
	if k == "" {
		return "", false
	}
	if best := s.indexTraced(namespace, recent).pick(k); best != "" {
		return best, true
	}
	return "", false
}

// TracedServiceNames 每个 K8s Service（键「命名空间/名字」）在链路里的名字，只列两者不同的（规则同 TracedName）。
// AIOps 引擎据此把 K8s Service 的实体（选中的 Pod、入口转给它）并到链路名的实体上；名字都相同时为空
func (s *ClusterSnapshot) TracedServiceNames() map[string]string {
	out := map[string]string{}
	indexes := map[string]tracedIndex{}
	for i := range s.Services {
		svc := &s.Services[i].Summary
		idx, ok := indexes[svc.Namespace]
		if !ok {
			idx = s.indexTraced(svc.Namespace, s.tracedRecency(svc.Namespace))
			indexes[svc.Namespace] = idx
		}
		if len(idx.workload) == 0 {
			continue
		}
		if _, traced := idx.recent[svc.Name]; traced {
			continue
		}
		k := s.ResolveService(svc.Namespace, svc.Name).WorkloadKey()
		if k == "" {
			continue
		}
		if best := idx.pick(k); best != "" {
			out[svc.Namespace+"/"+svc.Name] = best
		}
	}
	return out
}

// TracedNamesOf 这个工作负载在链路里的服务名（对应规则的反向：按 ResolveService 认到它的那些链路名，排好序）；认不出时为空。
// 方案按它找改动对象的服务指标
func (s *ClusterSnapshot) TracedNamesOf(namespace, kind, workload string) []string {
	want := ServiceTarget{Kind: kind, Workload: workload}.WorkloadKey()
	var out []string
	for name, k := range s.indexTraced(namespace, s.tracedRecency(namespace)).workload {
		if k == want {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// tracedIndex 一个命名空间里链路的服务名：最近见过没有，以及各自按对应规则认到的工作负载
type tracedIndex struct {
	recent   map[string]bool   // 链路名 → 最近 7 天见过没有（在最近的服务列表里的算见过）
	workload map[string]string // 链路名 → 认到的工作负载（类型/名字）；认不出的不列
}

// indexTraced 给 tracedRecency 列出的每个链路名认出工作负载
func (s *ClusterSnapshot) indexTraced(namespace string, recent map[string]bool) tracedIndex {
	idx := tracedIndex{recent: recent, workload: map[string]string{}}
	for name := range recent {
		if k := s.ResolveService(namespace, name).WorkloadKey(); k != "" {
			idx.workload[name] = k
		}
	}
	return idx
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

// pick 认到这个工作负载的链路名里挑一个：最近 7 天见过的优先（改名前的旧名字不会一直占着），再按字母序取第一个
// （几个名字同时在用时结果稳定，不随谁更晚来回换）；没有为空串
func (idx tracedIndex) pick(workloadKey string) string {
	best := ""
	for name, k := range idx.workload {
		if k != workloadKey {
			continue
		}
		if best == "" || idx.recent[name] && !idx.recent[best] || idx.recent[name] == idx.recent[best] && name < best {
			best = name
		}
	}
	return best
}

// BackendKeysOf 路由里这个服务可能写成的后端（namespace/K8s Service 名，与 HostRoute.Backends 同一格式），排序：
// 它自己的名字，加上按对应规则与它是同一个服务的 K8s Service
func (s *ClusterSnapshot) BackendKeysOf(namespace, name string) []string {
	keys := []string{namespace + "/" + name}
	k := s.ResolveService(namespace, name).WorkloadKey()
	for i := range s.Services {
		svc := &s.Services[i].Summary
		if svc.Namespace != namespace || svc.Name == name || k == "" {
			continue
		}
		if s.ResolveService(namespace, svc.Name).WorkloadKey() == k {
			keys = append(keys, namespace+"/"+svc.Name)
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

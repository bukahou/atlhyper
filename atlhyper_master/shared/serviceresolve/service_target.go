package serviceresolve

import (
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/machine"
)

// ServiceTarget 一个服务按对应规则认到的 Pod 与工作负载
type ServiceTarget struct {
	// Pods 这个服务的 Pod；对不上、或工作负载在而 Pod 都没了（副本为 0）时为 nil
	Pods []*cluster.Pod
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
	return cluster.ObjectKey(t.K8sNamespace, t.Kind, t.Workload)
}

// serviceWorkloadKinds 服务背后可能是的工作负载类型，同名查找按这个顺序
var serviceWorkloadKinds = []string{"Deployment", "StatefulSet", "DaemonSet"}

// ResolveService 一个服务（链路里的服务名，或 K8s Service 名）按对应规则认到的 Pod 与工作负载（不分环境，见 ResolveServiceEnv）
func (s Resolver) ResolveService(namespace, name string) ServiceTarget {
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
func (s Resolver) ResolveServiceEnv(namespace, name string, env *string) ServiceTarget {
	if machine.IsOutside(namespace) { // 跑在外面的机器上：集群里没有它的 Pod 与工作负载，同名的是另一个
		return ServiceTarget{}
	}
	p := s.placementOf(namespace, name, env)
	t := s.resolveAt(p, namespace, name)
	if p.known && t.K8sNamespace == "" {
		// 记下的 K8s 命名空间里已经没有这个服务的对象：不用这个落点，与没记下时一样按服务的命名空间认
		return s.resolveAt(servicePlacement{}, namespace, name)
	}
	return t
}

// resolveAt 按落点 p 认（规则见 ResolveServiceEnv）
func (s Resolver) resolveAt(p servicePlacement, namespace, name string) ServiceTarget {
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
		if idle.Workload == "" && s.HasWorkload(k8sNs, wl[0], wl[1]) {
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
		if idle.Workload == "" && s.HasWorkload(k8sNs, kind, name) {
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
func (s Resolver) placementOf(namespace, name string, env *string) servicePlacement {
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
func (s Resolver) knownPlacement(namespace, name string, env *string) string {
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
func (s Resolver) recordedWorkloads(namespace, name string, env *string) []*apm.ServiceWorkload {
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
func (s Resolver) ServicePods(namespace, name string) []*cluster.Pod {
	return s.ResolveService(namespace, name).Pods
}

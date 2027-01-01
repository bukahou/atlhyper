package serviceresolve

import (
	"slices"

	"AtlHyper/model/cluster"
	"AtlHyper/model/kube"
)

// SelectedWorkloadKey K8s Service 选中的 Pod 同属的工作负载（「类型/名字」，与 ServiceTarget.WorkloadKey 同一写法），只看 K8s：
// 同命名空间、标签满足选择器的 Pod（PodsSelectedBy）的所有者。没有选择器、没选中 Pod、Pod 不全属于一个工作负载时为空串
func (s Resolver) SelectedWorkloadKey(svc *cluster.Service) string {
	kind, name := s.commonOwner(s.PodsSelectedBy(svc.Summary.Namespace, svc.Selector))
	return ServiceTarget{Kind: kind, Workload: name}.WorkloadKey()
}

// commonOwner 这些 Pod 同属的工作负载（ReplicaSet 换成它的 Deployment）；不全相同或认不出时为空
func (s Resolver) commonOwner(pods []*cluster.Pod) (kind, name string) {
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
func (s Resolver) PodWorkload(namespace, name string) (kind, workload string) {
	for i := range s.Pods {
		if p := &s.Pods[i]; p.Summary.Namespace == namespace && p.Summary.Name == name {
			return s.podWorkload(p)
		}
	}
	return "", ""
}

// podWorkload Pod 所属的 Deployment / StatefulSet / DaemonSet；不属于这三类时为空
func (s Resolver) podWorkload(p *cluster.Pod) (kind, name string) {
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
func (s Resolver) PodsOwnedBy(namespace, ownerKind, owner string) (pods []*cluster.Pod, replicaSets []string) {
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
func (s Resolver) PodsSelectedBy(namespace string, selector map[string]string) []*cluster.Pod {
	if len(selector) == 0 {
		return nil
	}
	var out []*cluster.Pod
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

// WithBackends 另一份 services，每个都带上后面的 Pod（SelectedBackends）；不动传进来的
func (s Resolver) WithBackends(services []cluster.Service) []cluster.Service {
	out := append([]cluster.Service(nil), services...)
	for i := range out {
		out[i].Backends = s.SelectedBackends(&out[i])
	}
	return out
}

// SelectedBackends Service 后面的 Pod：Agent 带了 EndpointSlice 信息就照用；没带时按选择器从快照的 Pod 推出
// （与端点控制器认 Pod 的规则一致：同命名空间、标签满足选择器、没结束；就绪看 Ready 条件）。没有选择器的返回 nil
func (s Resolver) SelectedBackends(svc *cluster.Service) *cluster.ServiceBackends {
	if svc.Backends != nil {
		return svc.Backends
	}
	pods := s.PodsSelectedBy(svc.Summary.Namespace, svc.Selector)
	if pods == nil {
		return nil
	}
	out := &cluster.ServiceBackends{Endpoints: []cluster.BackendEndpoint{}}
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
		out.Endpoints = append(out.Endpoints, cluster.BackendEndpoint{
			Address: p.Status.PodIP, Ready: ready, NodeName: p.Summary.NodeName,
			TargetRef: &kube.K8sRef{Kind: "Pod", Namespace: p.Summary.Namespace, Name: p.Summary.Name},
		})
	}
	return out
}

// GatewayNameLabel Gateway API 约定实现给它为一个 Gateway 建的资源（Service、Deployment 等）打的标签，值 = Gateway 的名字
const GatewayNameLabel = "gateway.networking.k8s.io/gateway-name"

// 认不出网关背后工作负载的原因（GatewayWorkload 的 why）
const (
	GatewayWorkloadNoService  = "no_service"  // 同命名空间里没有带 GatewayNameLabel = 这个网关的 Service
	GatewayWorkloadNoSelector = "no_selector" // 有这样的 Service，但没有选择器（端点由网关实现自己管）
	GatewayWorkloadNoPods     = "no_pods"     // 选择器选不中 Pod，或选中的 Pod 不同属一个工作负载
)

// GatewayWorkload 一个 Gateway 背后的工作负载：同命名空间里带 GatewayNameLabel = 它的名字、有选择器的 Service，
// 按选择器选中的 Pod 同属的 Deployment / StatefulSet / DaemonSet。只按标签与选择器认，⛔ 不按名字猜；
// 认不出时 name 为空，why 为原因（GatewayWorkload*）
func (s Resolver) GatewayWorkload(namespace, name string) (kind, workload, why string) {
	why = GatewayWorkloadNoService
	for i := range s.Services {
		svc := &s.Services[i]
		if svc.Summary.Namespace != namespace || svc.Labels[GatewayNameLabel] != name {
			continue
		}
		if len(svc.Selector) == 0 {
			if why == GatewayWorkloadNoService {
				why = GatewayWorkloadNoSelector
			}
			continue
		}
		if k, w := s.commonOwner(s.PodsSelectedBy(namespace, svc.Selector)); w != "" {
			return k, w, ""
		}
		why = GatewayWorkloadNoPods
	}
	return "", "", why
}

// WorkloadRef 快照里的一个工作负载（Deployment / StatefulSet / DaemonSet）
type WorkloadRef struct{ Kind, Namespace, Name string }

// WorkloadsBehind K8s Service 后面的工作负载：同命名空间、模板标签满足选择器、期望副本数不为 0 的，加上选中的 Pod 所属的。
// 按模板认、不只按 Pod 认：停旧起新的发布中途一个 Pod 都没有，这时照样要认得出后面是谁
// （Agent 只报 Deployment 的模板标签，另两类靠 Pod 认：它们换 Pod 时旧的删完马上建新的）。没有这个 Service、没有选择器时为空
func (s Resolver) WorkloadsBehind(namespace, service string) []WorkloadRef {
	var selector map[string]string
	for i := range s.Services {
		if svc := &s.Services[i]; svc.Summary.Namespace == namespace && svc.Summary.Name == service {
			selector = svc.Selector
		}
	}
	if len(selector) == 0 {
		return nil
	}
	var out []WorkloadRef
	add := func(kind, name string) {
		if ref := (WorkloadRef{kind, namespace, name}); name != "" && !slices.Contains(out, ref) {
			out = append(out, ref)
		}
	}
	for i := range s.Deployments {
		if d := &s.Deployments[i]; d.Summary.Namespace == namespace && !isZero(d.Spec.Replicas) && SelectorMatches(selector, d.Template.Labels) {
			add("Deployment", d.Summary.Name)
		}
	}
	for i := range s.StatefulSets {
		if st := &s.StatefulSets[i]; st.Summary.Namespace == namespace && !isZero(st.Spec.Replicas) && SelectorMatches(selector, st.Template.Labels) {
			add("StatefulSet", st.Summary.Name)
		}
	}
	for i := range s.DaemonSets {
		if d := &s.DaemonSets[i]; d.Summary.Namespace == namespace && d.Status.DesiredNumberScheduled > 0 && SelectorMatches(selector, d.Template.Labels) {
			add("DaemonSet", d.Summary.Name)
		}
	}
	for _, p := range s.PodsSelectedBy(namespace, selector) {
		add(s.podWorkload(p))
	}
	return out
}

func isZero(replicas *int32) bool { return replicas != nil && *replicas == 0 }

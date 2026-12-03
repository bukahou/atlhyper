package cluster

import model_v3 "AtlHyper/model_v3"

// ServicePods 一个服务（链路里的服务名，或 K8s Service 名）有哪些 Pod，依次：
//  1. 链路里给这个服务标了 Deployment（采集器打的 k8s.deployment.name）时，认这个 Deployment 的 Pod——服务名与 K8s 对象名不同也对得上；
//  2. 同名 K8s Service 有选择器时，认它选中的 Pod；
//  3. 同名的 Deployment / StatefulSet / DaemonSet 拥有的 Pod。
//
// 都对不上时为 nil（不知道）。服务列表、依赖图、运行时、剖析都按这一个规则认
func (s *ClusterSnapshot) ServicePods(namespace, name string) []*Pod {
	if s.OTel != nil {
		for i := range s.OTel.APMServices {
			a := &s.OTel.APMServices[i]
			if a.Namespace == namespace && a.Name == name && a.Workload != "" {
				if pods, _ := s.PodsOwnedBy(namespace, "Deployment", a.Workload); len(pods) > 0 {
					return pods
				}
			}
		}
	}
	for i := range s.Services {
		svc := &s.Services[i]
		if svc.Summary.Namespace == namespace && svc.Summary.Name == name && len(svc.Selector) > 0 {
			if pods := s.PodsSelectedBy(namespace, svc.Selector); len(pods) > 0 {
				return pods
			}
		}
	}
	for _, kind := range []string{"Deployment", "StatefulSet", "DaemonSet"} {
		if pods, _ := s.PodsOwnedBy(namespace, kind, name); len(pods) > 0 {
			return pods
		}
	}
	return nil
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

// PodsSelectedBy 同命名空间里标签满足选择器的 Pod（Service 认 Pod 的规则）；选择器为空时返回 nil：没有选择器的 Service 不指向 Pod
func (s *ClusterSnapshot) PodsSelectedBy(namespace string, selector map[string]string) []*Pod {
	if len(selector) == 0 {
		return nil
	}
	var out []*Pod
	for i := range s.Pods {
		p := &s.Pods[i]
		if p.Summary.Namespace == namespace && labelsMatch(selector, p.Labels) {
			out = append(out, p)
		}
	}
	return out
}

func labelsMatch(selector, labels map[string]string) bool {
	for k, v := range selector {
		if labels[k] != v {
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

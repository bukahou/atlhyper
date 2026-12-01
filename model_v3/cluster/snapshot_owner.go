package cluster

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

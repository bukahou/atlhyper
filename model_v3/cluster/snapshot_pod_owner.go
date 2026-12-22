package cluster

// OwnerRef 属主链上的一环：K8s 的 Kind（原样，如 ReplicaSet、自定义资源的 Kind）与名字（和 Pod 同一个命名空间）
type OwnerRef struct {
	Kind string
	Name string
}

// builtinKinds 会出现在 Pod 属主链上的 K8s 内置类型；不在里面的是自定义资源（operator 管的对象，快照里没有）
var builtinKinds = map[string]bool{
	"ReplicaSet": true, "Deployment": true, "StatefulSet": true, "DaemonSet": true, "Job": true, "CronJob": true,
	"ReplicationController": true, "Node": true,
}

// IsBuiltinKind 这个 Kind 是不是 K8s 内置的、会出现在 Pod 属主链上的类型（不是就是自定义资源）
func IsBuiltinKind(kind string) bool { return builtinKinds[kind] }

// PodOwnerChain Pod 的属主链（从近到远）：ReplicaSet → Deployment、Job → CronJob 按快照往上走一层；
// StatefulSet、DaemonSet 与自定义资源只有直接属主（快照里没有自定义资源，往上走不了）。
// 没有这个 Pod 时 found 为假；Pod 没有属主时链为空
func (s *ClusterSnapshot) PodOwnerChain(namespace, name string) (chain []OwnerRef, found bool) {
	for i := range s.Pods {
		p := &s.Pods[i].Summary
		if p.Namespace != namespace || p.Name != name {
			continue
		}
		if p.OwnerKind == "" || p.OwnerName == "" {
			return nil, true
		}
		chain = []OwnerRef{{Kind: p.OwnerKind, Name: p.OwnerName}}
		if up := s.ownerOf(namespace, p.OwnerKind, p.OwnerName); up != nil {
			chain = append(chain, *up)
		}
		return chain, true
	}
	return nil, false
}

// ownerOf ReplicaSet / Job 在快照里记的上一级；没有或不是这两类为 nil
func (s *ClusterSnapshot) ownerOf(namespace, kind, name string) *OwnerRef {
	switch kind {
	case "ReplicaSet":
		for i := range s.ReplicaSets {
			if rs := &s.ReplicaSets[i]; rs.Namespace == namespace && rs.Name == name && rs.OwnerKind != "" && rs.OwnerName != "" {
				return &OwnerRef{Kind: rs.OwnerKind, Name: rs.OwnerName}
			}
		}
	case "Job":
		for i := range s.Jobs {
			if j := &s.Jobs[i]; j.Namespace == namespace && j.Name == name && j.OwnerKind != "" && j.OwnerName != "" {
				return &OwnerRef{Kind: j.OwnerKind, Name: j.OwnerName}
			}
		}
	}
	return nil
}

// HasObject 快照里有没有这个对象（Deployment / StatefulSet / DaemonSet / Job / CronJob / Pod）；别的类型不知道，返回 known = 假
func (s *ClusterSnapshot) HasObject(namespace, kind, name string) (has, known bool) {
	switch kind {
	case "Deployment", "StatefulSet", "DaemonSet":
		return s.HasWorkload(namespace, kind, name), true
	case "Job":
		for i := range s.Jobs {
			if j := &s.Jobs[i]; j.Namespace == namespace && j.Name == name {
				return true, true
			}
		}
		return false, true
	case "CronJob":
		for i := range s.CronJobs {
			if j := &s.CronJobs[i]; j.Namespace == namespace && j.Name == name {
				return true, true
			}
		}
		return false, true
	case "Pod":
		_, found := s.PodOwnerChain(namespace, name)
		return found, true
	}
	return false, false
}

// HasWorkload 快照里有没有这个工作负载（Deployment / StatefulSet / DaemonSet；别的类型一律为假）
func (s *ClusterSnapshot) HasWorkload(namespace, kind, name string) bool {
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

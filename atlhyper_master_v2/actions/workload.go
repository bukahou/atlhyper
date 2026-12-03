package actions

import "AtlHyper/model_v3/cluster"

// workload 方案改的对象在快照里的样子：三种工作负载统一成同一组口径（改前的值、现在的值、达标判断都按它）
type workload struct {
	kind, namespace, name string
	template              *cluster.PodTemplate
	// replicas 设的副本数；DaemonSet 没有（每个合适的节点一个，不能扩缩）
	replicas *int32
	// want 应有几个；available / updated / unavailable 与 Deployment 状态里的同名字段同一个意思
	want, available, updated, unavailable int32
}

// findWorkload 快照里的这个对象；不在时为 nil
func findWorkload(snap *cluster.ClusterSnapshot, kind, ns, name string) *workload {
	if snap == nil {
		return nil
	}
	switch kind {
	case "Deployment":
		for i := range snap.Deployments {
			if d := &snap.Deployments[i]; d.Summary.Namespace == ns && d.Summary.Name == name {
				r := d.Summary.Replicas
				if d.Spec.Replicas != nil {
					r = *d.Spec.Replicas
				}
				return &workload{kind: kind, namespace: ns, name: name, template: &d.Template, replicas: &r,
					want: d.Summary.Replicas, available: d.Summary.Available, updated: d.Summary.Updated, unavailable: d.Summary.Unavailable}
			}
		}
	case "StatefulSet":
		for i := range snap.StatefulSets {
			if s := &snap.StatefulSets[i]; s.Summary.Namespace == ns && s.Summary.Name == name {
				r := s.Summary.Replicas
				if s.Spec.Replicas != nil {
					r = *s.Spec.Replicas
				}
				// StatefulSet 的状态里没有「不可用」：按换到新模板且可用的个数判
				return &workload{kind: kind, namespace: ns, name: name, template: &s.Template, replicas: &r,
					want: r, available: s.Summary.Available, updated: s.Summary.Updated}
			}
		}
	case "DaemonSet":
		for i := range snap.DaemonSets {
			if d := &snap.DaemonSets[i]; d.Summary.Namespace == ns && d.Summary.Name == name {
				return &workload{kind: kind, namespace: ns, name: name, template: &d.Template,
					want: d.Summary.DesiredNumberScheduled, available: d.Summary.NumberAvailable,
					updated: d.Summary.UpdatedNumberScheduled, unavailable: d.Summary.NumberUnavailable}
			}
		}
	}
	return nil
}

func (w *workload) container(name string) *cluster.ContainerDetail {
	for i := range w.template.Containers {
		if c := &w.template.Containers[i]; c.Name == name {
			return c
		}
	}
	return nil
}

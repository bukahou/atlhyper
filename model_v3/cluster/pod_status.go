package cluster

// PodStatusTerminating 正在被删除的 Pod 的状态（kubectl STATUS 一列的叫法，K8s 本身没有这个阶段）
const PodStatusTerminating = "Terminating"

// DisplayStatus 与 kubectl 的 STATUS 一列相近：正在被删除的写 Terminating（盖过其余各项）；
// 否则容器在等待且有原因时用原因（CrashLoopBackOff 等），其次是容器终止的原因，再其次是 Pod 的原因或阶段
func (p *Pod) DisplayStatus() string {
	if p.Summary.DeletionTimestamp != nil {
		return PodStatusTerminating
	}
	for _, c := range p.Containers {
		if c.State == "waiting" && c.StateReason != "" {
			return c.StateReason
		}
	}
	for _, c := range p.Containers {
		if c.State == "terminated" && c.StateReason != "" {
			return c.StateReason
		}
	}
	if p.Status.Reason != "" {
		return p.Status.Reason
	}
	return p.Status.Phase
}

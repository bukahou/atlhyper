package cluster

// DisplayStatus 与 kubectl 的 STATUS 一列相近：容器在等待且有原因时用原因（CrashLoopBackOff 等），
// 其次是容器终止的原因，再其次是 Pod 的原因或阶段
func (p *Pod) DisplayStatus() string {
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

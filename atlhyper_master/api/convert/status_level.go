package convert

import (
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// failingWaitReasons 容器卡在等待、且不会自己好起来的原因（K8s 的原因代码）
var failingWaitReasons = map[string]bool{
	"CrashLoopBackOff":           true,
	"ImagePullBackOff":           true,
	"ErrImagePull":               true,
	"InvalidImageName":           true,
	"CreateContainerConfigError": true,
	"CreateContainerError":       true,
	"RunContainerError":          true,
}

// containerStateLevel 容器状态 → 显示等级
func containerStateLevel(c *cluster.PodContainerDetail) model.StatusLevel {
	switch c.State {
	case "running":
		if c.Ready {
			return model.StatusSuccess
		}
		return model.StatusWarning
	case "waiting":
		if failingWaitReasons[c.StateReason] {
			return model.StatusError
		}
		return model.StatusWarning
	case "terminated":
		if c.StateReason == "Completed" {
			return model.StatusInfo
		}
		return model.StatusError
	default:
		return model.StatusDefault
	}
}

// PodStatusReason Pod 出了什么事的原因代码（页面按代码翻译）：被节点赶走的说被赶走（缺哪样资源），
// 其余是第一个处于故障状态的容器的原因（K8s 的原因，如 CrashLoopBackOff）；没有为空
func PodStatusReason(p *cluster.Pod) string {
	if p.IsEvicted() {
		return evictedReason(p)
	}
	return failingContainerReason(p)
}

// failingContainerReason 第一个处于故障状态的容器的原因代码；没有为空
func failingContainerReason(p *cluster.Pod) string {
	for i := range p.Containers {
		if containerStateLevel(&p.Containers[i]) == model.StatusError {
			return p.Containers[i].StateReason
		}
	}
	return ""
}

// PodStatusLevel Pod → 显示等级。阶段是 Running 的 Pod 也可能有容器在 CrashLoopBackOff，要看容器
// （清单的「不正常的在前」排序与列表行的状态点共用这一条规则）
func PodStatusLevel(p *cluster.Pod) model.StatusLevel {
	switch p.Status.Phase {
	case "Failed":
		return model.StatusError
	case "Succeeded":
		return model.StatusInfo
	case "Pending", "Running":
		if failingContainerReason(p) != "" {
			return model.StatusError
		}
		if p.Status.Phase == "Pending" || !p.IsReady() {
			return model.StatusWarning
		}
		return model.StatusSuccess
	default:
		return model.StatusDefault
	}
}

// namespaceStatusLevel 命名空间阶段 → 显示等级
func namespaceStatusLevel(phase string) model.StatusLevel {
	switch phase {
	case "Active":
		return model.StatusSuccess
	case "Terminating":
		return model.StatusInfo
	default:
		return model.StatusDefault
	}
}

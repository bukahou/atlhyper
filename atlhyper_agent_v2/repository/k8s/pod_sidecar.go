// pod_sidecar.go 写成初始化容器的 sidecar（spec.initContainers 里 restartPolicy: Always 的）。

package k8s

import (
	"slices"

	"AtlHyper/atlhyper_agent_v2/sdk"

	corev1 "k8s.io/api/core/v1"
)

// sidecar 从启动一直跑到 Pod 结束，和主容器一样占资源、会重启、会没就绪；K8s 把它写在初始化容器里只是为了排启动顺序。
// 所以算进容器清单（kubectl 的 READY 一列也这样数）：只当成初始化容器的话，它的重启与内存超限看不到，
// 而 metrics-server 给的用量是整个 Pod 的合计，拿去和主容器一个的上限比会高出好几倍。

// splitContainers 把 Pod 的容器分成一直在跑的（主容器在前、sidecar 在后）与跑完就退的初始化容器
func splitContainers(spec *corev1.PodSpec) (running, setup []corev1.Container) {
	running = slices.Clone(spec.Containers)
	for i := range spec.InitContainers {
		if sdk.IsSidecar(&spec.InitContainers[i]) {
			running = append(running, spec.InitContainers[i])
		} else {
			setup = append(setup, spec.InitContainers[i])
		}
	}
	return running, setup
}

// podInitializing 主容器还在等初始化容器时 K8s 写的原因
const podInitializing = "PodInitializing"

// blockingSidecar 挡着主容器起不来的那个 sidecar 的原因；都在跑、或没有 sidecar 时为空
func blockingSidecar(running []corev1.Container, statuses map[string]corev1.ContainerStatus) (reason, message string) {
	for i := range running {
		if !sdk.IsSidecar(&running[i]) {
			continue
		}
		if w := statuses[running[i].Name].State.Waiting; w != nil && w.Reason != "" && w.Reason != podInitializing {
			return w.Reason, w.Message
		}
	}
	return "", ""
}

// sidecarsOf 模板里的 sidecar；没有时是空的（不是 nil）
func sidecarsOf(spec *corev1.PodSpec) []corev1.Container {
	running, _ := splitContainers(spec)
	return running[len(spec.Containers):]
}

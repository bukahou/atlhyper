package k8s

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
)

// 被节点赶走的 Pod：原因是 Evicted，不是容器最后留下的「出错退出」「状态不明」；缺的是哪样资源照 kubelet 写的那几个名字给
func TestConvertPod_Evicted(t *testing.T) {
	for name, c := range map[string]struct{ message, starved string }{
		"节点磁盘不够":       {"The node was low on resource: ephemeral-storage. Threshold quantity: 2Gi, available: 1Gi. Container app was using 5Gi, request is 0. ", "ephemeral-storage"},
		"节点内存不够":       {"The node was low on resource: memory. Threshold quantity: 100Mi, available: 90Mi. ", "memory"},
		"超过自己的上限":      {"Pod ephemeral local storage usage exceeds the total limit of containers 1Gi. ", ""},
		"认不出的资源不给":     {"The node was low on resource: example.com/widgets. ", ""},
		"没有写原因的照旧说被驱逐": {"", ""},
	} {
		pod := ConvertPod(makeK8sPod("web-1", "shop", string(corev1.PodFailed), func(p *corev1.Pod) {
			p.Spec.Containers = []corev1.Container{{Name: "app", Image: "img"}}
			p.Status.Reason, p.Status.Message = "Evicted", c.message
			p.Status.ContainerStatuses = []corev1.ContainerStatus{{Name: "app", State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "ContainerStatusUnknown", ExitCode: 137}}}}
		}))
		if pod.Status.Reason != "Evicted" || pod.Status.Message != c.message || pod.Status.StarvedResource != c.starved {
			t.Errorf("%s：%+v", name, pod.Status)
		}
	}
	// 自己出错退出的不变：原因仍是容器的
	pod := ConvertPod(makeK8sPod("web-1", "shop", string(corev1.PodFailed), func(p *corev1.Pod) {
		p.Spec.Containers = []corev1.Container{{Name: "app", Image: "img"}}
		p.Status.ContainerStatuses = []corev1.ContainerStatus{{Name: "app", State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "Error", ExitCode: 1}}}}
	}))
	if pod.Status.Reason != "Error" || pod.Status.StarvedResource != "" {
		t.Errorf("自己出错退出：%+v", pod.Status)
	}
}

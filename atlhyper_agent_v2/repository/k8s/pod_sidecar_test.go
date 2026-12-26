package k8s

import (
	"testing"

	"AtlHyper/model_v3/cluster"

	corev1 "k8s.io/api/core/v1"
)

// podWithSidecar 一个主容器、一个普通初始化容器、一个 restartPolicy: Always 的初始化容器（sidecar）
func podWithSidecar(phase string, mutate func(p *corev1.Pod)) *corev1.Pod {
	always := corev1.ContainerRestartPolicyAlways
	return makeK8sPod("checkout-0", "shop", phase, func(p *corev1.Pod) {
		p.Spec.InitContainers = []corev1.Container{{Name: "render-config", Image: "app:v1"}, {Name: "store", Image: "store:v1", RestartPolicy: &always}}
		p.Spec.Containers = []corev1.Container{{Name: "app", Image: "app:v1"}}
		p.Status.InitContainerStatuses = []corev1.ContainerStatus{
			{Name: "render-config", State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "Completed"}}},
			{Name: "store", Ready: true, RestartCount: 2, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}},
		}
		p.Status.ContainerStatuses = []corev1.ContainerStatus{{Name: "app", Ready: true, RestartCount: 1, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}}}
		if mutate != nil {
			mutate(p)
		}
	})
}

func containerNames(list []cluster.PodContainerDetail) []string {
	names := make([]string, 0, len(list))
	for _, c := range list {
		names = append(names, c.Name)
	}
	return names
}

// sidecar 与主容器一起跑到 Pod 结束：算进容器清单、就绪数与重启数；普通的初始化容器照旧
func TestConvertPod_SidecarCountsAsContainer(t *testing.T) {
	pod := ConvertPod(podWithSidecar("Running", nil))
	if got := containerNames(pod.Containers); len(got) != 2 || got[0] != "app" || got[1] != "store" {
		t.Errorf("容器 = %v，要主容器在前、sidecar 在后", got)
	}
	if got := containerNames(pod.InitContainers); len(got) != 1 || got[0] != "render-config" {
		t.Errorf("初始化容器 = %v，只该有普通的那个", got)
	}
	if pod.Status.Ready != "2/2" || pod.Status.Restarts != 3 {
		t.Errorf("就绪 %q、重启 %d，要 2/2 与 3", pod.Status.Ready, pod.Status.Restarts)
	}
}

// 用量是整个 Pod 的合计：sidecar 的内存要记在它自己名下，不能只剩主容器一个、把合计当成它的
func TestConvertPod_SidecarNotReady(t *testing.T) {
	pod := ConvertPod(podWithSidecar("Running", func(p *corev1.Pod) { p.Status.InitContainerStatuses[1].Ready = false }))
	if pod.Status.Ready != "1/2" || len(pod.Containers) != 2 || pod.Containers[1].Ready {
		t.Errorf("就绪 %q，容器 %+v", pod.Status.Ready, pod.Containers)
	}
}

// sidecar 起不来时主容器一直在等初始化：原因要写 sidecar 的，不写「正在初始化」
func TestConvertPod_SidecarBlocksStart(t *testing.T) {
	waiting := func(reason, message string) corev1.ContainerState {
		return corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: reason, Message: message}}
	}
	blocked := ConvertPod(podWithSidecar("Pending", func(p *corev1.Pod) {
		p.Status.InitContainerStatuses[1].Ready = false
		p.Status.InitContainerStatuses[1].State = waiting("CrashLoopBackOff", "back-off 10s")
		p.Status.ContainerStatuses[0].Ready = false
		p.Status.ContainerStatuses[0].State = waiting("PodInitializing", "")
	}))
	if blocked.Status.Reason != "CrashLoopBackOff" || blocked.Status.Message != "back-off 10s" {
		t.Errorf("原因 %q（%q），要 sidecar 的 CrashLoopBackOff", blocked.Status.Reason, blocked.Status.Message)
	}
	starting := ConvertPod(podWithSidecar("Pending", func(p *corev1.Pod) {
		p.Status.InitContainerStatuses[1].Ready = false
		p.Status.ContainerStatuses[0].Ready = false
		p.Status.ContainerStatuses[0].State = waiting("PodInitializing", "")
	}))
	if starting.Status.Reason != "PodInitializing" {
		t.Errorf("sidecar 在跑、还没就绪：原因 %q，要照旧 PodInitializing", starting.Status.Reason)
	}
}

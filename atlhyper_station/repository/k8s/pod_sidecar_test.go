package k8s

import (
	"encoding/json"
	"strings"
	"testing"

	"AtlHyper/model_v3/cluster"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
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

func templateWithSidecar() corev1.PodTemplateSpec {
	return corev1.PodTemplateSpec{Spec: podWithSidecar("Running", func(p *corev1.Pod) {
		p.Spec.InitContainers[1].Resources.Limits = corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("4Gi")}
	}).Spec}
}

// 工作负载的模板：sidecar 另列一份、带镜像与资源量，不混进主容器（旧版主控把 Containers 里的都当主容器，
// 混进去会被记成一次发布、给出能改它的建议）；普通的初始化容器两边都不进
func TestConvertPodTemplate_Sidecars(t *testing.T) {
	spec := templateWithSidecar().Spec
	tpl := convertPodTemplate(&spec)
	if len(tpl.Containers) != 1 || tpl.Containers[0].Name != "app" {
		t.Errorf("主容器照旧只有一个：%+v", tpl.Containers)
	}
	if len(tpl.Sidecars) != 1 || tpl.Sidecars[0].Name != "store" || tpl.Sidecars[0].Image != "store:v1" || tpl.Sidecars[0].Limits["memory"] != "4Gi" {
		t.Errorf("sidecar 带镜像与资源量：%+v", tpl.Sidecars)
	}
	// 没有 sidecar 时是空数组：主控分得开「没有」与「旧版的不带」
	b, err := json.Marshal(convertPodTemplate(&corev1.PodSpec{Containers: []corev1.Container{{Name: "app"}}}))
	if err != nil || !strings.Contains(string(b), `"sidecars":[]`) {
		t.Errorf("没有 sidecar：%s %v", b, err)
	}
}

// 历史版本里各 sidecar 用的镜像：主控停着时换过的，起来后按它补记
func TestConvertReplicaSet_SidecarImages(t *testing.T) {
	one := int32(1)
	rs := ConvertReplicaSet(&appsv1.ReplicaSet{Spec: appsv1.ReplicaSetSpec{Replicas: &one, Template: templateWithSidecar()}})
	if rs.Image != "app:v1" || len(rs.SidecarImages) != 1 || rs.SidecarImages["store"] != "store:v1" {
		t.Errorf("主容器的镜像照旧，sidecar 的另给：%+v %v", rs.Image, rs.SidecarImages)
	}
	plain := ConvertReplicaSet(&appsv1.ReplicaSet{Spec: appsv1.ReplicaSetSpec{Replicas: &one}})
	if plain.SidecarImages != nil {
		t.Errorf("没有 sidecar 的不带：%v", plain.SidecarImages)
	}
}

// Pod 里的 sidecar 标出来（容器清单里照旧和主容器排在一起）
func TestConvertPod_SidecarMarked(t *testing.T) {
	pod := ConvertPod(podWithSidecar("Running", nil))
	if pod.Containers[0].Sidecar || !pod.Containers[1].Sidecar || pod.InitContainers[0].Sidecar {
		t.Errorf("只有 store 是 sidecar：%+v %+v", pod.Containers, pod.InitContainers)
	}
}

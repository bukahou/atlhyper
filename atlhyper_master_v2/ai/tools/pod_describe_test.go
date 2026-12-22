package tools

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"AtlHyper/model_v3/command"
)

func rawPod(t *testing.T) string {
	t.Helper()
	started := metav1.NewTime(time.Date(2026, 12, 4, 23, 32, 10, 0, time.UTC))
	finished := metav1.NewTime(time.Date(2026, 12, 4, 23, 31, 58, 0, time.UTC))
	pod := corev1.Pod{
		TypeMeta:   metav1.TypeMeta{APIVersion: "v1", Kind: "Pod"},
		ObjectMeta: metav1.ObjectMeta{Namespace: "shop", Name: "api-7d9f", ManagedFields: []metav1.ManagedFieldsEntry{{Manager: "kubelet"}}},
		Spec: corev1.PodSpec{NodeName: "node-2", Containers: []corev1.Container{
			{Name: "app", Resources: corev1.ResourceRequirements{
				Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse("100m"), corev1.ResourceMemory: resource.MustParse("128Mi")},
				Limits:   corev1.ResourceList{corev1.ResourceMemory: resource.MustParse("256Mi")},
			}},
			{Name: "sidecar"},
		}},
		Status: corev1.PodStatus{Phase: corev1.PodRunning, ContainerStatuses: []corev1.ContainerStatus{
			{Name: "app", Ready: true, RestartCount: 3, State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{StartedAt: started}},
				LastTerminationState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "OOMKilled", ExitCode: 137, FinishedAt: finished}}},
			{Name: "sidecar", RestartCount: 5, State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}},
				LastTerminationState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{Reason: "Error", ExitCode: 1, FinishedAt: finished}}},
		}},
	}
	b, err := json.Marshal(pod)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// describe Pod 给整理好的要点（状态、重启次数、上次被终止的原因、资源上下限），⛔ 不给原始对象：字段名会被模型抄进正文
func TestQueryCluster_DescribePodGivesBrief(t *testing.T) {
	runner := &recordingRunner{result: &command.Result{Success: true, Output: rawPod(t)}}
	reg := clusterRegistry(runner)
	out, err := call(reg, allowAll, `{"action":"describe","kind":"Pod","namespace":"shop","name":"api-7d9f"}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"Pod shop/api-7d9f", "节点 node-2", "Running", "就绪 1/2",
		"容器 app", "运行中（2026-12-04T23:32:10Z 起）", "重启 3 次", "上次被终止：OOMKilled（退出码 137，2026-12-04T23:31:58Z）",
		"CPU 申请 100m、上限 没写", "内存 申请 128Mi、上限 256Mi",
		"容器 sidecar", "等待中（CrashLoopBackOff）", "没就绪", "重启 5 次", "上次被终止：Error（退出码 1",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("缺少 %q：\n%s", want, out)
		}
	}
	for _, field := range []string{"restartCount", "containerStatuses", "lastState", "managedFields", "{"} {
		if strings.Contains(out, field) {
			t.Errorf("要点里不该有原始对象的字段 %q：\n%s", field, out)
		}
	}
	if req := runner.reqs[0]; req.Action != command.ActionDynamic || req.Params["command"] != "describe" || req.TargetName != "api-7d9f" {
		t.Errorf("照旧经 Agent 读这个 Pod：%+v", req)
	}
}

// get 照旧给原始对象（Pod 只去掉容器终止信息的文字，见 TestGetPodDropsTerminationMessage）；别的类型的 describe 也照旧，工作负载的只加字段
func TestQueryCluster_GetKeepsRawObject(t *testing.T) {
	raw := rawPod(t)
	runner := &recordingRunner{result: &command.Result{Success: true, Output: raw}}
	reg := clusterRegistry(runner)
	out, err := call(reg, allowAll, `{"action":"get","kind":"Pod","namespace":"shop","name":"api-7d9f"}`)
	var got any
	var want map[string]any
	if err != nil || json.Unmarshal([]byte(out), &got) != nil || json.Unmarshal([]byte(raw), &want) != nil {
		t.Fatalf("get Pod：%v", err)
	}
	delete(want["metadata"].(map[string]any), "managedFields") // 只是篇幅（Agent 本来就去掉）
	if !reflect.DeepEqual(got, any(want)) {
		t.Errorf("get Pod 给原始对象：%s", out)
	}
	if described, err := call(reg, allowAll, `{"action":"describe","kind":"ReplicaSet","namespace":"shop","name":"api"}`); err != nil || described != out {
		t.Errorf("别的类型的 describe 与 get 相同：%v", err)
	}
	// 工作负载的 describe 只加字段：原来的字段与值一个不少
	described, err := call(reg, allowAll, `{"action":"describe","kind":"Deployment","namespace":"shop","name":"api"}`)
	var all map[string]any
	if err != nil || json.Unmarshal([]byte(described), &all) != nil {
		t.Fatalf("describe Deployment：%v %s", err, described)
	}
	for k, v := range want {
		if !reflect.DeepEqual(all[k], v) {
			t.Errorf("describe Deployment 的 %s 与 get 不同", k)
		}
	}
}

// Agent 给的不是 Pod 对象时报错（⛔ 不把半截结果当成要点）
func TestQueryCluster_DescribePodUnparsable(t *testing.T) {
	runner := &recordingRunner{result: &command.Result{Success: true, Output: "not json"}}
	if _, err := call(clusterRegistry(runner), allowAll, `{"action":"describe","kind":"Pod","namespace":"shop","name":"x"}`); err == nil {
		t.Error("应报错")
	}
}

// 工具说明让「看 Pod 状态」优先用 describe（说明与参数 schema 同一份定义）
func TestQueryCluster_DescriptionPrefersDescribeForPods(t *testing.T) {
	tool := queryClusterTool(Deps{Commands: &recordingRunner{}, ToolTimeout: time.Second})
	schema := string(tool.InputSchema())
	if !strings.Contains(tool.Description(), "看 Pod 的状态") || !strings.Contains(schema, "看 Pod 状态优先用它") {
		t.Errorf("说明：%s\nschema：%s", tool.Description(), schema)
	}
}

// 正在被删除的 Pod：要点里写明发起删除的时刻、宽限多久、什么时候到期；没在删除的不写
func TestDescribePod_BeingDeleted(t *testing.T) {
	var pod corev1.Pod
	if err := json.Unmarshal([]byte(rawPod(t)), &pod); err != nil {
		t.Fatal(err)
	}
	if got := briefOfPod(&pod).text(); strings.Contains(got, "正在被删除") {
		t.Errorf("没在删除：\n%s", got)
	}
	deadline := metav1.NewTime(time.Date(2026, 12, 9, 6, 7, 53, 0, time.UTC))
	grace := int64(600)
	pod.DeletionTimestamp, pod.DeletionGracePeriodSeconds = &deadline, &grace
	got := briefOfPod(&pod).text()
	if !strings.Contains(got, "Pod 正在被删除（自 2026-12-09T05:57:53Z 起，宽限 600 秒，到 2026-12-09T06:07:53Z 仍未结束会被强制结束）") {
		t.Errorf("正在被删除：\n%s", got)
	}
}

// 重启 0 次、没有上一次被终止的记录：只说这个 Pod 实例上没有（⛔ 不写成没有被终止过 / 没有被结束过），给 Pod 的创建时刻，
// 并写明要看的时间段早于创建时刻时之前实例的结束记录看不到（工具不知道要看哪一段）。
// 阳性对照：有终止记录的容器照常写原因；所有容器都有记录时不加创建时刻那一行
func TestDescribePod_NoTerminationRecord(t *testing.T) {
	var pod corev1.Pod
	if err := json.Unmarshal([]byte(rawPod(t)), &pod); err != nil {
		t.Fatal(err)
	}
	pod.CreationTimestamp = metav1.NewTime(time.Date(2026, 12, 8, 5, 57, 30, 0, time.UTC))
	if got := briefOfPod(&pod).text(); strings.Contains(got, "Pod 创建于") || strings.Contains(got, "没有上一次结束的记录") {
		t.Errorf("每个容器都有终止记录时不加：\n%s", got)
	}
	pod.Status.ContainerStatuses[1] = corev1.ContainerStatus{Name: "sidecar", Ready: true,
		State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{StartedAt: pod.CreationTimestamp}}}
	got := briefOfPod(&pod).text()
	for _, want := range []string{
		"上次被终止：OOMKilled（退出码 137",
		"容器 sidecar：运行中", "重启 0 次", "没有上一次结束的记录（只说明这个 Pod 实例上没有，不等于没被结束过）",
		"Pod 创建于 2026-12-08T05:57:30Z", "早于这个时刻", "之前实例的结束记录在这里看不到",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("缺 %q：\n%s", want, got)
		}
	}
	for _, bad := range []string{"没有被终止过", "没有被结束过"} {
		if strings.Contains(got, bad) {
			t.Errorf("不得写 %q：\n%s", bad, got)
		}
	}
}

package baseline

import (
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

// critical 事件只在它说的那件事现在还在时算：Pod 排上了、起来了，事件还留在 K8s 里一小时，不该再挂 5 分钟
func TestExtractEventAnomalies_OnlyWhileTheTroubleLasts(t *testing.T) {
	now := time.Now()
	ready := func(p cluster.Pod, status string) cluster.Pod {
		p.Status.Conditions = []cluster.PodCondition{{Type: "Ready", Status: status}}
		return p
	}
	onNode := func(p cluster.Pod) cluster.Pod {
		p.Summary.NodeName = "node-1"
		return p
	}
	creating := makeContainer("app", "waiting", "ContainerCreating", false, 0, "")
	starting := makeContainer("app", "running", "", false, 0, "")
	good := makeContainer("app", "running", "", true, 0, "")
	for _, tc := range []struct {
		name, reason string
		pod          cluster.Pod
		want         bool
	}{
		{"还没排上", "FailedScheduling", ready(makePod("shop", "p", "Pending", 0, creating), "False"), true},
		{"排上了，还在起", "FailedScheduling", onNode(ready(makePod("shop", "p", "Pending", 0, creating), "False")), false},
		{"卷还没挂上", "FailedMount", onNode(ready(makePod("shop", "p", "Pending", 0, creating), "False")), true},
		{"卷挂上了，容器在跑、还没就绪", "FailedMount", onNode(ready(makePod("shop", "p", "Running", 0, starting), "False")), false},
		{"卷接上了，容器在跑、还没就绪", "FailedAttachVolume", onNode(ready(makePod("shop", "p", "Running", 0, starting), "False")), false},
		{"镜像拉不下来", "Failed", onNode(ready(makePod("shop", "p", "Pending", 0, makeContainer("app", "waiting", "ImagePullBackOff", false, 0, "")), "False")), true},
		{"反复退出，这一刻在跑但没就绪", "BackOff", onNode(ready(makePod("shop", "p", "Running", 3, starting), "False")), true},
		{"已经就绪", "BackOff", onNode(ready(makePod("shop", "p", "Running", 1, good), "True")), false},
		{"任务的 Pod 重试之后跑完了", "BackOff", onNode(ready(makePod("shop", "p", "Succeeded", 1, makeContainer("app", "terminated", "Completed", false, 1, "")), "False")), false},
		{"没有就绪条件时看容器：都就绪", "BackOff", onNode(makePod("shop", "p", "Running", 1, good)), false},
		{"没有就绪条件时看容器：有一个没就绪", "BackOff", onNode(makePod("shop", "p", "Running", 1, good, starting)), true},
		{"没有就绪条件、也没有容器状态：当还没好", "FailedScheduling", makePod("shop", "p", "Pending", 0), true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{tc.pod}, Events: []cluster.Event{makeEvent("Warning", tc.reason, "Pod", "shop", "p", now.Add(-2*time.Minute))}}
			if got := findResult(extractEventAnomalies(snap, now.Unix()), "shop/pod/p", "critical_event") != nil; got != tc.want {
				t.Errorf("%s：算不算 = %v，要 %v", tc.reason, got, tc.want)
			}
		})
	}
}

// 较新的一条说的事已经过去、较早的一条还在：按还在的那条报
func TestExtractEventAnomalies_OverEventDoesNotMaskOneThatLasts(t *testing.T) {
	now := time.Now()
	pod := makePod("shop", "p", "Running", 3, makeContainer("app", "running", "", false, 3, ""))
	pod.Summary.NodeName = "node-1"
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{pod}, Events: []cluster.Event{
		makeEvent("Warning", "BackOff", "Pod", "shop", "p", now.Add(-3*time.Minute)),
		makeEvent("Warning", "FailedMount", "Pod", "shop", "p", now.Add(-time.Minute)),
	}}
	r := findResult(extractEventAnomalies(snap, now.Unix()), "shop/pod/p", "critical_event")
	if r == nil || r.Detail != "BackOff: " {
		t.Errorf("应按还没过去的 BackOff 报，得 %+v", r)
	}
}

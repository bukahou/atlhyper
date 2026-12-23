package baseline

import (
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

// slowStart Deployment shop/api 滚动更新中：两个旧副本还在接请求，新版本的 Pod 建出来 age 了、在跑但没就绪
func slowStart(now time.Time, age time.Duration, change func(d *cluster.Deployment, pod *cluster.Pod)) *cluster.ClusterSnapshot {
	pod := makePodWithOwner("shop", "api-new-y", "Running", 0, "ReplicaSet", "api-new", makeContainer("app", "running", "", false, 0, ""))
	pod.Summary.CreatedAt = now.Add(-age)
	d := makeDeployment("shop", "api", 2, 2)
	d.Summary.Available = 2
	if change != nil {
		change(&d, &pod)
	}
	rs := makeReplicaSet("shop", "api-new", "api")
	rs.Revision = "2"
	return &cluster.ClusterSnapshot{FetchedAt: now, Deployments: []cluster.Deployment{d}, ReplicaSets: []cluster.ReplicaSet{rs}, Pods: []cluster.Pod{pod}}
}

func TestStartingPods_NotReadyIsNotATroubleYet(t *testing.T) {
	now := time.Now()
	available := func(status string) []cluster.DeploymentCondition {
		return []cluster.DeploymentCondition{{Type: "Available", Status: status}}
	}
	seconds := func(n int32) *int32 { return &n }
	for _, tc := range []struct {
		name   string
		age    time.Duration
		change func(d *cluster.Deployment, pod *cluster.Pod)
		counts bool
	}{
		{"旧副本够数，建出来三分钟", 3 * time.Minute, nil, false},
		{"满十分钟还没就绪", 10*time.Minute + time.Second, nil, true},
		{"可用副本不够", 3 * time.Minute, func(d *cluster.Deployment, _ *cluster.Pod) { d.Summary.Available = 1 }, true},
		{"少一个，K8s 按滚动更新的策略认为够", 3 * time.Minute, func(d *cluster.Deployment, _ *cluster.Pod) {
			d.Summary.Replicas, d.Summary.Available, d.Status.Conditions = 4, 3, available("True")
		}, false},
		{"K8s 认为不够", 3 * time.Minute, func(d *cluster.Deployment, _ *cluster.Pod) {
			d.Summary.Available, d.Status.Conditions = 1, available("False")
		}, true},
		{"策略允许全停，一个可用的都没有", 3 * time.Minute, func(d *cluster.Deployment, _ *cluster.Pod) {
			d.Summary.Available, d.Status.Conditions = 0, available("True")
		}, true},
		{"自己写了二十分钟的期限", 15 * time.Minute, func(d *cluster.Deployment, _ *cluster.Pod) { d.Spec.ProgressDeadlineSeconds = seconds(1200) }, false},
		{"自己写了一分钟的期限", 2 * time.Minute, func(d *cluster.Deployment, _ *cluster.Pod) { d.Spec.ProgressDeadlineSeconds = seconds(60) }, true},
		{"写成不设期限的照十分钟", 11 * time.Minute, func(d *cluster.Deployment, _ *cluster.Pod) { d.Spec.ProgressDeadlineSeconds = seconds(1<<31 - 1) }, true},
		{"不知道什么时候建的", 0, func(_ *cluster.Deployment, pod *cluster.Pod) { pod.Summary.CreatedAt = time.Time{} }, true},
		{"不归 Deployment 管", 3 * time.Minute, func(_ *cluster.Deployment, pod *cluster.Pod) {
			pod.Summary.OwnerKind, pod.Summary.OwnerName = "StatefulSet", "api"
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			snap := slowStart(now, tc.age, tc.change)
			if got := findResult(ExtractDeterministicAnomaliesAt(snap, now, nil), "shop/pod/api-new-y", "container_anomaly") != nil; got != tc.counts {
				t.Errorf("没就绪算不算异常 = %v，要 %v", got, tc.counts)
			}
			metrics := indexPoints(extractPodMetrics(snap), "shop/pod/api-new-y")
			if _, got := metrics["not_ready_containers"]; got != tc.counts {
				t.Errorf("没就绪的容器数计不计 = %v，要 %v", got, tc.counts)
			}
			if _, ok := metrics["restart_count"]; !ok {
				t.Error("重启次数照记")
			}
		})
	}
}

// 起得慢只免「没就绪」：拉不到镜像、反复退出照报；就绪之后各项照记
func TestStartingPods_OtherTroublesStillCount(t *testing.T) {
	now := time.Now()
	for _, c := range []cluster.PodContainerDetail{makeContainer("app", "waiting", "ImagePullBackOff", false, 0, ""), makeContainer("app", "waiting", "CrashLoopBackOff", false, 2, "Error")} {
		snap := slowStart(now, time.Minute, func(_ *cluster.Deployment, pod *cluster.Pod) { pod.Containers = []cluster.PodContainerDetail{c} })
		if r := findResult(ExtractDeterministicAnomaliesAt(snap, now, nil), "shop/pod/api-new-y", "container_anomaly"); r == nil || r.Reason != c.StateReason {
			t.Errorf("%s 照报，得 %+v", c.StateReason, r)
		}
	}
	snap := slowStart(now, time.Minute, func(_ *cluster.Deployment, pod *cluster.Pod) { pod.Containers[0].Ready = true })
	assertMetric(t, indexPoints(extractPodMetrics(snap), "shop/pod/api-new-y"), "not_ready_containers", 0)
}

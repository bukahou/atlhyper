package baseline

import (
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

// StatefulSet、DaemonSet 换 Pod、扩容时，新的还在起：有别的副本在接请求就不算没就绪；一个能接请求的都没有、起来就退、
// 排不上节点、过了期限的照报
func TestStartingInPlace(t *testing.T) {
	now := time.Now()
	for _, tc := range []struct {
		name      string
		available int32
		age       time.Duration
		change    func(pod *cluster.Pod)
		counts    bool
	}{
		{"有别的副本，新的起了三分钟", 1, 3 * time.Minute, nil, false},
		{"有别的副本，新的过了十分钟还没起来", 1, 11 * time.Minute, nil, true},
		{"一个能接请求的都没有", 0, 3 * time.Minute, nil, true},
		{"起来就退", 1, 3 * time.Minute, func(pod *cluster.Pod) { pod.Containers[0].RestartCount = 1 }, true},
		{"排不上节点", 1, 3 * time.Minute, func(pod *cluster.Pod) {
			pod.Status.Conditions = []cluster.PodCondition{{Type: "PodScheduled", Status: "False"}}
		}, true},
		{"早就在的坏了", 1, 24 * time.Hour, nil, true},
	} {
		for _, kind := range []string{"StatefulSet", "DaemonSet"} {
			t.Run(tc.name+" "+kind, func(t *testing.T) {
				pod := makePodWithOwner("shop", "db-1", "Running", 0, kind, "db", makeContainer("app", "running", "", false, 0, ""))
				pod.Summary.CreatedAt = now.Add(-tc.age)
				if tc.change != nil {
					tc.change(&pod)
				}
				snap := &cluster.ClusterSnapshot{FetchedAt: now, Pods: []cluster.Pod{pod}}
				if kind == "StatefulSet" {
					snap.StatefulSets = []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Namespace: "shop", Name: "db", Replicas: 3, Ready: tc.available, Available: tc.available, CreatedAt: now.Add(-24 * time.Hour)}}}
				} else {
					snap.DaemonSets = []cluster.DaemonSet{{Summary: cluster.DaemonSetSummary{Namespace: "shop", Name: "db", DesiredNumberScheduled: 3, NumberReady: tc.available, NumberAvailable: tc.available, CreatedAt: now.Add(-24 * time.Hour)}}}
				}
				if got := findResult(ExtractDeterministicAnomaliesAt(snap, now, nil), "shop/pod/db-1", "container_anomaly") != nil; got != tc.counts {
					t.Errorf("算不算没就绪 = %v，要 %v", got, tc.counts)
				}
				if _, got := indexPoints(extractPodMetrics(snap), "shop/pod/db-1")["not_ready_containers"]; got != tc.counts {
					t.Errorf("没就绪的容器数计不计 = %v，要 %v", got, tc.counts)
				}
			})
		}
	}
}

package tools

import (
	"fmt"
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

// 被赶走、替它的已经在跑的旧 Pod 不算有问题，也不占明细的名额；还没有谁替它的照旧算
func TestPodsOfWorkload_ReplacedPodsAreFine(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Second)
	created, gone := now.Add(-48*time.Hour), now.Add(-24*time.Hour)
	evicted := func(name string) cluster.Pod {
		return cluster.Pod{Summary: cluster.PodSummary{Namespace: "shop", Name: name, OwnerKind: "ReplicaSet", OwnerName: "checkout-1", CreatedAt: created},
			Status: cluster.PodStatus{Phase: "Failed", Ready: "0/1", Reason: cluster.PodReasonEvicted,
				Conditions: []cluster.PodCondition{{Type: "Ready", Status: "False", LastTransitionTime: gone.Format(time.RFC3339)}}},
			Containers: []cluster.PodContainerDetail{{Name: "app", State: "terminated", StateReason: "ContainerStatusUnknown"}}}
	}
	running := func(name string, at time.Time, ready bool) cluster.Pod {
		p := cluster.Pod{Summary: cluster.PodSummary{Namespace: "shop", Name: name, OwnerKind: "ReplicaSet", OwnerName: "checkout-1", CreatedAt: at},
			Status:     cluster.PodStatus{Phase: "Running", Ready: "1/1", Conditions: []cluster.PodCondition{{Type: "Ready", Status: "True"}}},
			Containers: []cluster.PodContainerDetail{{Name: "app", State: "running", Ready: true}}}
		if !ready {
			p.Status.Ready, p.Status.Conditions, p.Containers[0].Ready = "0/1", nil, false
		}
		return p
	}
	six := func(more ...cluster.Pod) (pods []cluster.Pod) {
		for i := range 6 {
			pods = append(pods, evicted(fmt.Sprintf("checkout-1-old%d", i)))
		}
		return append(pods, more...)
	}
	for _, c := range []struct {
		name            string
		pods            []cluster.Pod
		problems, items int
	}{
		{"替它们的在跑", six(running("checkout-1-new", gone.Add(time.Second), true)), 0, 0},
		{"替它们的在跑，另一个没就绪", six(running("checkout-1-new", gone.Add(time.Second), true), running("checkout-1-slow", now.Add(-time.Hour), false)), 1, 1},
		{"还没有谁替它们", six(running("checkout-1-other", created, true)), 6, maxDescribedPods},
	} {
		snap := &cluster.ClusterSnapshot{Pods: c.pods}
		var pods []*cluster.Pod
		for i := range snap.Pods {
			pods = append(pods, &snap.Pods[i])
		}
		got := podsOfWorkload(snap, queryClusterParams{}, pods, now)
		if got.WithProblems != c.problems || len(got.Items) != c.items {
			t.Errorf("%s：有问题的 %d 个、列了 %d 个，要 %d、%d", c.name, got.WithProblems, len(got.Items), c.problems, c.items)
		}
	}
}

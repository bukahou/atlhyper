package baseline

import (
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

// StatefulSet 与 DaemonSet 不可用到一半时同样有「不可用」信号；正常滚动更新、缩到 0、刚建出来的没有
func TestInPlaceImpact(t *testing.T) {
	now := time.Now()
	type podIs struct {
		ready  bool
		age    time.Duration
		rev    string
		reason string // 卡在什么上
	}
	const old = 24 * time.Hour
	stateful := func(desired int32, current, update string, born time.Duration, pods ...podIs) *cluster.ClusterSnapshot {
		snap := &cluster.ClusterSnapshot{FetchedAt: now}
		ready := int32(0)
		for i, p := range pods {
			state, restarts := "running", int32(0)
			if p.reason != "" {
				state = "waiting"
			}
			if p.reason == "CrashLoopBackOff" {
				restarts = 3
			}
			pod := makePodWithOwner("shop", "db-"+string(rune('0'+i)), "Running", 0, "StatefulSet", "db", makeContainer("app", state, p.reason, p.ready, restarts, ""))
			pod.Summary.CreatedAt = now.Add(-p.age)
			pod.Labels = map[string]string{cluster.StatefulSetRevisionLabel: p.rev}
			if p.ready {
				ready++
			}
			snap.Pods = append(snap.Pods, pod)
		}
		snap.StatefulSets = []cluster.StatefulSet{{
			Summary: cluster.StatefulSetSummary{Namespace: "shop", Name: "db", Replicas: desired, Ready: ready, Available: ready, CreatedAt: now.Add(-born)},
			Status:  cluster.StatefulSetStatus{CurrentRevision: current, UpdateRevision: update},
		}}
		return snap
	}
	for _, tc := range []struct {
		name string
		snap *cluster.ClusterSnapshot
		want string // db-0 或第一个没就绪的那个的说明；空 = 没有信号
	}{
		{"唯一的一个没就绪", stateful(1, "a", "a", old, podIs{age: old, rev: "a"}), "StatefulSet shop/db 不可用 100%"},
		{"三个里两个没就绪", stateful(3, "a", "a", old, podIs{age: old, rev: "a"}, podIs{age: old, rev: "a"}, podIs{ready: true, age: old, rev: "a"}), "StatefulSet shop/db 不可用 67%"},
		{"三个里一个没就绪", stateful(3, "a", "a", old, podIs{age: old, rev: "a"}, podIs{ready: true, age: old, rev: "a"}, podIs{ready: true, age: old, rev: "a"}), ""},
		{"前一个起不来，后面的还没建", stateful(3, "a", "a", old, podIs{age: old, rev: "a"}), "StatefulSet shop/db 不可用 100%"},
		{"唯一的一个重建了，一直没起来", stateful(1, "a", "a", old, podIs{age: 3 * time.Minute, rev: "a"}), "StatefulSet shop/db 不可用 100%"},
		{"滚动更新，新的在起", stateful(1, "a", "b", old, podIs{age: 3 * time.Minute, rev: "b"}), ""},
		{"滚动更新，旧的正在停", stateful(2, "a", "b", old, podIs{age: old, rev: "a"}, podIs{ready: true, age: time.Minute, rev: "b"}), ""},
		{"滚动更新，新的拉不到镜像", stateful(1, "a", "b", old, podIs{age: 3 * time.Minute, rev: "b", reason: "ImagePullBackOff"}), "StatefulSet shop/db 不可用 100%"},
		{"滚动更新，新的过了十分钟还没起来", stateful(1, "a", "b", old, podIs{age: 11 * time.Minute, rev: "b"}), "StatefulSet shop/db 不可用 100%"},
		{"两个里一个换了节点，正在起", stateful(2, "a", "a", old, podIs{age: time.Minute, rev: "a"}, podIs{ready: true, age: old, rev: "a"}), ""},
		{"刚建出来", stateful(1, "a", "a", 3*time.Minute, podIs{age: 3 * time.Minute, rev: "a"}), ""},
		{"建出来半小时，卷一直绑不上", stateful(1, "a", "a", 30*time.Minute, podIs{age: 30 * time.Minute, rev: "a", reason: "ContainerCreating"}), ""},
		{"建出来半小时，起来就退", stateful(1, "a", "a", 30*time.Minute, podIs{age: 30 * time.Minute, rev: "a", reason: "CrashLoopBackOff"}), "StatefulSet shop/db 不可用 100%"},
		{"缩到 0，最后一个正在停", stateful(0, "a", "a", old, podIs{age: old, rev: "a"}), ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := ""
			if r := findResult(ExtractDeterministicAnomaliesAt(tc.snap, now, nil), "shop/pod/db-0", "deployment_impact"); r != nil {
				got = r.Detail
			}
			if got != tc.want {
				t.Errorf("得 %q，要 %q", got, tc.want)
			}
		})
	}
}

// DaemonSet：一半节点上没就绪算；滚动更新时正在起的不算
func TestInPlaceImpact_DaemonSet(t *testing.T) {
	now := time.Now()
	build := func(updated int32, age time.Duration) *cluster.ClusterSnapshot {
		bad := makePodWithOwner("ops", "agent-1", "Running", 0, "DaemonSet", "agent", makeContainer("app", "running", "", false, 0, ""))
		bad.Summary.CreatedAt = now.Add(-age)
		return &cluster.ClusterSnapshot{FetchedAt: now, Pods: []cluster.Pod{bad},
			DaemonSets: []cluster.DaemonSet{{Summary: cluster.DaemonSetSummary{Namespace: "ops", Name: "agent", DesiredNumberScheduled: 1, UpdatedNumberScheduled: updated, CreatedAt: now.Add(-24 * time.Hour)}}}}
	}
	for _, tc := range []struct {
		name string
		snap *cluster.ClusterSnapshot
		want bool
	}{{"坏了", build(1, time.Hour), true}, {"滚动更新中，正在起", build(0, time.Minute), false}} {
		r := findResult(ExtractDeterministicAnomaliesAt(tc.snap, now, nil), "ops/pod/agent-1", "deployment_impact")
		if (r != nil) != tc.want {
			t.Errorf("%s：有没有信号 = %v，要 %v", tc.name, r != nil, tc.want)
		}
	}
}

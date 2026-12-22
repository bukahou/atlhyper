package baseline

import (
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

var crashMemT0 = time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

// crashMemPod 一个运行中的单容器 Pod；ended 为容器上一次结束的时刻（零值 = 没结束过）
func crashMemPod(name string, created time.Time, restarts int32, ended time.Time) cluster.Pod {
	c := cluster.PodContainerDetail{Name: "app", State: "running", Ready: true, RestartCount: restarts}
	if !ended.IsZero() {
		c.LastTerminationReason = "OOMKilled"
		c.LastTerminationTime = ended.UTC().Format(time.RFC3339)
	}
	return cluster.Pod{
		Summary:    cluster.PodSummary{Namespace: "default", Name: name, CreatedAt: created},
		Status:     cluster.PodStatus{Phase: "Running", Restarts: restarts},
		Containers: []cluster.PodContainerDetail{c},
	}
}

func crashMemSnap(pods ...cluster.Pod) *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{Pods: pods}
}

func TestCrashMemory_RepeatWithinWindow(t *testing.T) {
	created := crashMemT0.Add(-time.Hour)
	cases := []struct {
		name string
		gap  time.Duration // 两次结束相隔
		want bool
	}{
		{"相隔 7 分钟：第二次起", 7 * time.Minute, true},
		{"相隔正好 30 分钟：第二次起", RepeatCrashWindow, true},
		{"相隔 31 分钟：按只结束过一次算", 31 * time.Minute, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := NewCrashMemory()
			first := crashMemT0
			if got := m.Observe("c1", crashMemSnap(crashMemPod("p", created, 1, first)), first.Add(10*time.Second)); got.Has("default", "p", "app") {
				t.Fatal("第一次结束不应算第二次起")
			}
			second := first.Add(tc.gap)
			got := m.Observe("c1", crashMemSnap(crashMemPod("p", created, 2, second)), second.Add(10*time.Second))
			if got.Has("default", "p", "app") != tc.want {
				t.Errorf("第二次结束算第二次起 = %v，want %v", !tc.want, tc.want)
			}
		})
	}
}

// 同一次结束只记一次：沿用的旧快照、重复投递反复报同一个时刻，或乱序到的更早的快照，都不算又结束了一次
func TestCrashMemory_SameTerminationCountsOnce(t *testing.T) {
	created := crashMemT0.Add(-time.Hour)
	m := NewCrashMemory()
	snap := crashMemSnap(crashMemPod("p", created, 1, crashMemT0))
	for i := 0; i < 5; i++ {
		if got := m.Observe("c1", snap, crashMemT0.Add(time.Duration(i)*10*time.Second)); got.Has("default", "p", "app") {
			t.Fatalf("第 %d 次看到同一次结束不应算第二次起", i+1)
		}
	}
	second := crashMemT0.Add(5 * time.Minute)
	if got := m.Observe("c1", crashMemSnap(crashMemPod("p", created, 2, second)), second); !got.Has("default", "p", "app") {
		t.Fatal("真的又结束了一次应算第二次起")
	}
	// 乱序到的更早的快照：报的是第一次结束，不算又一次，也不把记录倒回去
	if got := m.Observe("c1", snap, second.Add(10*time.Second)); got.Has("default", "p", "app") {
		t.Error("更早的那一次不是第二次起")
	}
	if got := m.Observe("c1", crashMemSnap(crashMemPod("p", created, 2, second)), second.Add(20*time.Second)); !got.Has("default", "p", "app") {
		t.Error("乱序之后再看到第二次结束，仍是第二次起")
	}
}

// 同名 Pod 被删掉重建（建好的时刻变了）：从头记，新 Pod 的第一次结束按只结束过一次算
func TestCrashMemory_ReplacedPodStartsOver(t *testing.T) {
	m := NewCrashMemory()
	oldCreated := crashMemT0.Add(-time.Hour)
	m.Observe("c1", crashMemSnap(crashMemPod("db-0", oldCreated, 1, crashMemT0)), crashMemT0)
	newCreated := crashMemT0.Add(2 * time.Minute)
	ended := crashMemT0.Add(6 * time.Minute)
	if got := m.Observe("c1", crashMemSnap(crashMemPod("db-0", newCreated, 1, ended)), ended); got.Has("default", "db-0", "app") {
		t.Error("重建后的第一次结束不应算第二次起")
	}
}

// 正常的滚动替换、缩容：被替换的 Pod 容器这一次的状态变成结束（退出码 0 / 143），上一次结束不变，不算又结束了一次；
// Pod 从快照里消失后记录清掉。与「刚崩溃过」一致：这些情况下也没有信号
func TestCrashMemory_ReplacementAndScaleDownNotCrashes(t *testing.T) {
	m := NewCrashMemory()
	created := crashMemT0.Add(-time.Hour)
	running := crashMemPod("api-1", created, 1, crashMemT0)
	m.Observe("c1", crashMemSnap(running), crashMemT0)

	stopping := running
	stopping.Containers = []cluster.PodContainerDetail{running.Containers[0]}
	stopping.Containers[0].State, stopping.Containers[0].StateReason, stopping.Containers[0].Ready = "terminated", "Completed", false
	del := crashMemT0.Add(3 * time.Minute)
	stopping.Summary.DeletionTimestamp = &del
	snap := crashMemSnap(stopping, crashMemPod("api-2", crashMemT0.Add(2*time.Minute), 0, time.Time{}))
	if got := m.Observe("c1", snap, del); got.Has("default", "api-1", "app") || got.Has("default", "api-2", "app") {
		t.Error("被替换的 Pod 停下来不算又结束了一次")
	}
	if r := findResult(ExtractDeterministicAnomaliesAt(snap, del, nil), "default/pod/api-1", "container_anomaly"); r != nil {
		t.Errorf("对照：「刚崩溃过」对停下来的容器也不报，实际 %+v", r)
	}

	m.Observe("c1", crashMemSnap(crashMemPod("api-2", crashMemT0.Add(2*time.Minute), 0, time.Time{})), del.Add(time.Minute))
	if n := m.tracked("c1"); n != 0 {
		t.Errorf("Pod 不在快照里了记录应清掉，还记着 %d 个", n)
	}
}

// 一次性的容器正常退出（退出码 0，Pod 已 Succeeded）：不记；「刚崩溃过」也不报
func TestCrashMemory_CompletedOneShotNotRecorded(t *testing.T) {
	m := NewCrashMemory()
	pod := crashMemPod("job-1-x", crashMemT0.Add(-10*time.Minute), 1, crashMemT0.Add(-5*time.Minute))
	pod.Status.Phase = "Succeeded"
	pod.Containers[0].State, pod.Containers[0].StateReason, pod.Containers[0].Ready = "terminated", "Completed", false
	snap := crashMemSnap(pod)
	m.Observe("c1", snap, crashMemT0)
	if n := m.tracked("c1"); n != 0 {
		t.Errorf("已结束的 Pod 不记，实际记着 %d 个", n)
	}
	if r := findResult(ExtractDeterministicAnomaliesAt(snap, crashMemT0, nil), "default/pod/job-1-x", "container_anomaly"); r != nil {
		t.Errorf("对照：「刚崩溃过」对已结束的 Pod 也不报，实际 %+v", r)
	}
}

// 有界：上一次结束早于 RepeatCrashWindow 的不留；这一轮 Pod 没采到（沿用 / 留空）时不按在不在清
func TestCrashMemory_Bounded(t *testing.T) {
	m := NewCrashMemory()
	created := crashMemT0.Add(-time.Hour)
	m.Observe("c1", crashMemSnap(crashMemPod("p", created, 1, crashMemT0)), crashMemT0)
	m.Observe("c1", crashMemSnap(crashMemPod("p", created, 1, crashMemT0)), crashMemT0.Add(RepeatCrashWindow+time.Second))
	if n := m.tracked("c1"); n != 0 {
		t.Errorf("早于 30 分钟的结束不应留着，还记着 %d 个", n)
	}

	m.Observe("c1", crashMemSnap(crashMemPod("q", created, 1, crashMemT0)), crashMemT0)
	notCollected := &cluster.ClusterSnapshot{StaleKinds: []cluster.StaleKind{{Kind: cluster.StaleKindPods, Unavailable: true}}}
	m.Observe("c1", notCollected, crashMemT0.Add(time.Minute))
	if n := m.tracked("c1"); n != 1 {
		t.Errorf("Pod 没采到的那一轮不应清记录，记着 %d 个", n)
	}
	second := crashMemT0.Add(4 * time.Minute)
	if got := m.Observe("c1", crashMemSnap(crashMemPod("q", created, 2, second)), second); !got.Has("default", "q", "app") {
		t.Error("没采到的那一轮之后又结束了一次，应算第二次起")
	}
	if got := (*CrashMemory)(nil).Observe("c1", crashMemSnap(crashMemPod("q", created, 2, second)), second); got != nil {
		t.Error("没有记录（nil）时都按只结束过一次算")
	}
}

// 规则在 classifyContainerAnomaly 一处：近期第二次起的，稳定就绪满 5 分钟也不提前结束
func TestClassify_RepeatedCrashKeepsWindow(t *testing.T) {
	ended := crashMemT0
	readySince := ended.Add(20 * time.Second)
	now := readySince.Add(RecentCrashStableReady + time.Minute)
	c := cluster.PodContainerDetail{Name: "app", State: "running", Ready: true, RestartCount: 2,
		LastTerminationReason: "OOMKilled", LastTerminationTime: ended.Format(time.RFC3339)}
	if got := classifyContainerAnomaly(&c, readySince, now, false); got != "" {
		t.Errorf("只结束过一次、稳定就绪满 5 分钟：提前结束，实际 %q", got)
	}
	if got := classifyContainerAnomaly(&c, readySince, now, true); got != "OOMKilled" {
		t.Errorf("近期第二次起：照旧挂着，实际 %q", got)
	}
	if got := classifyContainerAnomaly(&c, readySince, ended.Add(RecentCrashWindow+2*time.Minute), true); got != "" {
		t.Errorf("近期第二次起，过了 10 分钟窗口照常结束，实际 %q", got)
	}
}

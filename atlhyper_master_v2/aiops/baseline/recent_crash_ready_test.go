package baseline

import (
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

// 「刚崩溃过」（运行中、上一次结束在 10 分钟内）：重新就绪后一直就绪满 RecentCrashStableReady、其间没有再结束的，提前结束；
// 就绪时刻读不到、就绪早于上一次结束（没看到它掉过）、容器自己没就绪、Pod 没就绪的，照旧挂满窗口
func TestContainerAnomaly_RecentCrashEndsWhenStablyReady(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	crashAt := now.Add(-6 * time.Minute)
	ts := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
	cases := []struct {
		name       string
		lastReason string
		ready      bool   // 容器的就绪
		condStatus string // Pod 就绪条件；空 = 没有这一条
		condAt     string // 就绪条件变化的时刻
		want       string // 空 = 不报
	}{
		{"崩溃后 15 秒就绪、已就绪 5 分 45 秒", "OOMKilled", true, "True", ts(crashAt.Add(15 * time.Second)), ""},
		{"非内存超限的结束同样提前结束", "Error", true, "True", ts(crashAt.Add(15 * time.Second)), ""},
		{"刚好就绪满 5 分钟", "OOMKilled", true, "True", ts(now.Add(-RecentCrashStableReady)), ""},
		{"就绪 4 分 59 秒", "OOMKilled", true, "True", ts(now.Add(-RecentCrashStableReady + time.Second)), "OOMKilled"},
		{"就绪 4 分钟（Error）", "Error", true, "True", ts(now.Add(-4 * time.Minute)), "RecentCrash"},
		{"就绪时刻早于这次结束（没看到它掉过）", "OOMKilled", true, "True", ts(crashAt.Add(-time.Hour)), "OOMKilled"},
		{"就绪时刻读不到", "OOMKilled", true, "True", "", "OOMKilled"},
		{"就绪时刻是零值", "OOMKilled", true, "True", "0001-01-01T00:00:00Z", "OOMKilled"},
		{"没有就绪条件", "OOMKilled", true, "", "", "OOMKilled"},
		{"Pod 没就绪", "OOMKilled", true, "False", ts(crashAt.Add(15 * time.Second)), "OOMKilled"},
		{"容器自己没就绪", "Error", false, "True", ts(crashAt.Add(15 * time.Second)), "RecentCrash"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			pod := cluster.Pod{
				Summary: cluster.PodSummary{Namespace: "default", Name: "p"},
				Status:  cluster.PodStatus{Phase: "Running", Restarts: 1},
				Containers: []cluster.PodContainerDetail{{Name: "app", State: "running", Ready: tc.ready, RestartCount: 1,
					LastTerminationReason: tc.lastReason, LastTerminationTime: ts(crashAt)}},
			}
			if tc.condStatus != "" {
				pod.Status.Conditions = []cluster.PodCondition{{Type: "Ready", Status: tc.condStatus, LastTransitionTime: tc.condAt}}
			}
			snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{pod}}
			got := ""
			if r := findResult(extractContainerAnomalies(snap, now.Unix(), nil), "default/pod/p", "container_anomaly"); r != nil {
				got = r.Reason
			}
			if got != tc.want {
				t.Errorf("原因 = %q，want %q", got, tc.want)
			}
		})
	}
}

// 提前结束只看这一次结束之后的就绪：就绪之后又结束了一次（结束时刻晚于就绪时刻），信号重新出现
func TestContainerAnomaly_RecentCrashReturnsAfterNewCrash(t *testing.T) {
	now := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	ts := func(t time.Time) string { return t.UTC().Format(time.RFC3339) }
	pod := cluster.Pod{
		Summary: cluster.PodSummary{Namespace: "default", Name: "p"},
		// 第一次结束后就绪了 7 分钟，刚才又因内存超限结束、已重新跑起来（还没就绪，就绪条件仍是上一次的 True：状态还没同步过来）
		Status: cluster.PodStatus{Phase: "Running", Restarts: 2,
			Conditions: []cluster.PodCondition{{Type: "Ready", Status: "True", LastTransitionTime: ts(now.Add(-7 * time.Minute))}}},
		Containers: []cluster.PodContainerDetail{{Name: "app", State: "running", Ready: true, RestartCount: 2,
			LastTerminationReason: "OOMKilled", LastTerminationTime: ts(now.Add(-20 * time.Second))}},
	}
	snap := &cluster.ClusterSnapshot{Pods: []cluster.Pod{pod}}
	r := findResult(extractContainerAnomalies(snap, now.Unix(), nil), "default/pod/p", "container_anomaly")
	if r == nil || r.Reason != "OOMKilled" {
		t.Fatalf("又结束过一次应重新报 OOMKilled，实际 %+v", r)
	}
}

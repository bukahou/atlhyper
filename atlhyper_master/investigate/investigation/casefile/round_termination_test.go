package casefile

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
)

// recurredPodIncident 一起 Pod 事件：t0 开始，7 分钟后进恢复观察，之后隔 gap 又复发（完整时间线，同一起）
func recurredPodIncident(gap time.Duration) (*database.AIOpsIncident, []*database.AIOpsIncidentTimeline, time.Time) {
	t0 := time.Date(2026, 12, 8, 1, 0, 0, 0, time.UTC)
	recovered := t0.Add(7 * time.Minute)
	again := recovered.Add(gap)
	inc := &database.AIOpsIncident{ID: "inc-round", ClusterID: "cluster-a", State: "incident", Severity: "high", StartedAt: t0,
		Recurrence: 1, Subject: "shop/pod/cache-0", RootCause: "shop/pod/cache-0", Source: database.IncidentSourceDetector}
	timeline := []*database.AIOpsIncidentTimeline{
		{IncidentID: inc.ID, Timestamp: t0, EventType: aiops.TimelineStateChange, Detail: "状态变更: healthy → warning"},
		{IncidentID: inc.ID, Timestamp: recovered, EventType: aiops.TimelineRecoveryStarted, Detail: "状态变更 → recovery (风险 50)"},
		{IncidentID: inc.ID, Timestamp: again, EventType: aiops.TimelineRecurrence, Detail: "复发 (风险 50)"},
	}
	return inc, timeline, t0
}

// roundContext 按这起事件拼调查上下文（完整与删得最多两档），返回 Pod 状态与同类 Pod 两节：
// 事件 Pod cache-0 与同类 Pod cache-1 的容器 cache 上次退出都在 lastEnd（为空串时不写时刻）
func roundContext(t *testing.T, inc *database.AIOpsIncident, timeline []*database.AIOpsIncidentTimeline, lastEnd string) map[string][2]string {
	t.Helper()
	pod := func(name string) cluster.Pod {
		p := casefiletest.PodWith("shop", name, cluster.PodContainerDetail{Name: "cache", State: "running", RestartCount: 1,
			LastTerminationReason: "OOMKilled", LastTerminationTime: lastEnd})
		p.Summary.NodeName = "node-a"
		return p
	}
	repo := &casefiletest.MockIncidentRepo{Incident: inc, Timeline: timeline,
		Entities: []*database.AIOpsIncidentEntity{{IncidentID: inc.ID, EntityKey: "shop/pod/cache-0", Role: "root_cause"}}}
	e := &Sources{IncidentRepo: repo}
	e.Store = &casefiletest.SnapshotStore{Snap: &cluster.ClusterSnapshot{Pods: []cluster.Pod{pod("cache-0"), pod("cache-1")}}}
	ev, err := e.AssembleIncidentContext(context.Background(), inc.ID)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string][2]string{}
	for name, level := range map[string]int{"完整": 0, "最短": len(truncLevels)} {
		pc := ev.PromptContext(level)
		out[name] = [2]string{pc.PodStates, pc.PeerPods}
	}
	return out
}

// 复发时上一次退出按这一轮的起点判：早于这一轮起点再往前 10 分钟的是之前留下的，写明不是这一轮的原因（事件 Pod 与同类 Pod 都写）；
// 这一轮的起点按完整时间线分轮（与事件页同一个算法）：恢复后不到 1 小时复发算同一轮，满 1 小时起新一轮。时刻没有或认不出时写明核对不了
func TestRoundContext_TerminationJudgedByRoundStart(t *testing.T) {
	const earlier, unknown = "早于这一轮起点", "结束时刻未知"
	for _, tc := range []struct {
		name string
		gap  time.Duration
		// lastEnd 上一次退出的时刻：相对事件开始（fromStart）或这一轮起点（fromRound）
		lastEnd func(t0, round time.Time) string
		want    string // 两节里都要有的标注；空 = 两种标注都不该有
	}{
		{"上一轮的退出_隔了 12540 秒复发", 12540 * time.Second, func(t0, _ time.Time) string { return t0.Add(2 * time.Minute).Format(time.RFC3339) }, earlier},
		{"隔 3599 秒复发_同一轮", 3599 * time.Second, func(t0, _ time.Time) string { return t0.Add(2 * time.Minute).Format(time.RFC3339) }, ""},
		{"隔 3600 秒复发_新一轮", 3600 * time.Second, func(t0, _ time.Time) string { return t0.Add(2 * time.Minute).Format(time.RFC3339) }, earlier},
		{"早于这一轮起点 601 秒", 3600 * time.Second, func(_, round time.Time) string { return round.Add(-601 * time.Second).Format(time.RFC3339) }, earlier},
		{"早于这一轮起点 600 秒_仍在窗口内", 3600 * time.Second, func(_, round time.Time) string { return round.Add(-600 * time.Second).Format(time.RFC3339) }, ""},
		{"这一轮起点前 120 秒", 3600 * time.Second, func(_, round time.Time) string { return round.Add(-120 * time.Second).Format(time.RFC3339) }, ""},
		{"没有结束时刻", 3600 * time.Second, func(time.Time, time.Time) string { return "" }, unknown},
		{"结束时刻认不出", 3600 * time.Second, func(time.Time, time.Time) string { return "yesterday" }, unknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			inc, timeline, t0 := recurredPodIncident(tc.gap)
			round := RoundStart(inc, timeline)
			for level, sections := range roundContext(t, inc, timeline, tc.lastEnd(t0, round)) {
				for i, section := range []string{"Pod 状态", "同类 Pod"} {
					got := sections[i]
					if !strings.Contains(got, "OOMKilled") {
						t.Fatalf("%s上下文的%s一节没有那次退出：\n%s", level, section, got)
					}
					for _, mark := range []string{earlier, unknown} {
						if has := strings.Contains(got, mark); has != (mark == tc.want) {
							t.Errorf("%s上下文的%s一节：标注「%s」应为 %v：\n%s", level, section, mark, mark == tc.want, got)
						}
					}
				}
			}
		})
	}
}

// 没复发过的事件：说法与改版前相同（早于这次事件开始的写「不是这次的原因」）
func TestRoundContext_FirstRoundWordingUnchanged(t *testing.T) {
	inc, timeline, t0 := recurredPodIncident(0)
	inc.Recurrence, timeline = 0, timeline[:1]
	sections := roundContext(t, inc, timeline, t0.Add(-3*time.Hour).Format(time.RFC3339))["完整"]
	if !strings.Contains(sections[0], "（早于这次事件开始，不是这次的原因）") {
		t.Errorf("Pod 状态一节：\n%s", sections[0])
	}
	if strings.Contains(sections[0], "这一轮") {
		t.Errorf("没复发过的不提「这一轮」：\n%s", sections[0])
	}
}

package core

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/baseline"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
)

const (
	crashSubject = "web/deployment/api"
	crashPod     = "web/pod/api-5d9f-x1"
)

// crashScenario 一个单容器、单副本 Deployment 的 Pod 在模拟时钟上的经历（时刻都从开始算）
type crashScenario struct {
	crashes    []time.Duration    // 每次因内存超限结束的时刻
	backoff    []time.Duration    // 每次结束后等多久才重新跑起来（CrashLoopBackOff）；缺的按 0
	readyDelay time.Duration      // 跑起来后多久就绪
	notReady   [][2]time.Duration // 没有重启、就绪中途掉了的时段 [从, 到)
}

func (sc crashScenario) backoffOf(k int) time.Duration {
	if k < len(sc.backoff) {
		return sc.backoff[k]
	}
	return 0
}

// crashMode 跑同一段经历时引擎用哪种做法（对照用）
type crashMode int

const (
	// crashCurrent 现在的做法：就绪满 5 分钟提前结束，近期已经结束过的不提前
	crashCurrent crashMode = iota
	// crashNoMemory 只看这一次结束之后的就绪（不记之前的结束，= 主控刚重启、或记结束之前的做法）
	crashNoMemory
	// crashWindowOnly 只看 10 分钟窗口（快照不带就绪时刻，不提前结束 = 最早的做法）
	crashWindowOnly
)

// pod 某一刻 Pod 的样子。hideReadyTime = 就绪条件不带变成就绪的时刻（读不到时刻时不提前结束，与只看 10 分钟窗口的做法相同）
func (sc crashScenario) pod(start, now time.Time, hideReadyTime bool) cluster.Pod {
	el := now.Sub(start)
	c := cluster.PodContainerDetail{Name: "api", State: "running", Ready: true}
	readySince := start.Add(-24 * time.Hour)
	notReadySince := readySince
	k := -1
	for i, at := range sc.crashes {
		if at <= el {
			k = i
		}
	}
	if k >= 0 {
		crashAt := sc.crashes[k]
		c.RestartCount = int32(k + 1)
		c.LastTerminationReason = "OOMKilled"
		c.LastTerminationTime = start.Add(crashAt).UTC().Format(time.RFC3339)
		runAt := crashAt + sc.backoffOf(k)
		switch {
		case el < runAt:
			c.State, c.StateReason, c.Ready = "waiting", "CrashLoopBackOff", false
		case el < runAt+sc.readyDelay:
			c.Ready = false
		}
		readySince = start.Add(runAt + sc.readyDelay)
		notReadySince = start.Add(crashAt)
	}
	for _, gap := range sc.notReady {
		if el >= gap[0] && el < gap[1] {
			c.Ready = false
			notReadySince = start.Add(gap[0])
		}
		if el >= gap[1] && start.Add(gap[1]).After(readySince) {
			readySince = start.Add(gap[1])
		}
	}
	cond := cluster.PodCondition{Type: "Ready", Status: "True", LastTransitionTime: readySince.UTC().Format(time.RFC3339)}
	if !c.Ready {
		cond = cluster.PodCondition{Type: "Ready", Status: "False", LastTransitionTime: notReadySince.UTC().Format(time.RFC3339)}
	}
	if hideReadyTime {
		cond.LastTransitionTime = ""
	}
	return cluster.Pod{
		Summary:    cluster.PodSummary{Namespace: "web", Name: "api-5d9f-x1", OwnerKind: "ReplicaSet", OwnerName: "api-5d9f", NodeName: "n1"},
		Status:     cluster.PodStatus{Phase: "Running", Restarts: c.RestartCount, Conditions: []cluster.PodCondition{cond}},
		Containers: []cluster.PodContainerDetail{c},
	}
}

func (sc crashScenario) snapshot(start, now time.Time, hideReadyTime bool) *cluster.ClusterSnapshot {
	pod := sc.pod(start, now, hideReadyTime)
	var ready int32
	if pod.Containers[0].Ready {
		ready = 1
	}
	return &cluster.ClusterSnapshot{
		ClusterID: mergeCluster, FetchedAt: now,
		Nodes:       []cluster.Node{{Summary: cluster.NodeSummary{Name: "n1"}}},
		Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "web", Name: "api", Replicas: 1, Ready: ready, Available: ready}}},
		ReplicaSets: []cluster.ReplicaSet{{CommonMeta: kube.CommonMeta{Namespace: "web", Name: "api-5d9f", OwnerKind: "Deployment", OwnerName: "api"},
			Replicas: 1, ReadyReplicas: ready, AvailableReplicas: ready}},
		Pods: []cluster.Pod{pod},
	}
}

// crashChange 主体的一次事件变化，at 从开始算
type crashChange struct {
	kind aiops.TransitionKind
	at   time.Duration
}

// crashRun 按 Agent 默认的 10 秒一份快照，从开始前 20 分钟（先学基线）跑到 total，每一轮记下的东西
type crashRun struct {
	at      []time.Duration // 这一轮的时刻
	reason  []string        // Pod 上「容器异常」信号的原因码；空 = 这一轮没有
	risk    []float64       // Pod 的最终风险
	changes []crashChange
}

const crashInterval = 10 * time.Second

func runCrashScenario(t *testing.T, sc crashScenario, mode crashMode, total time.Duration) crashRun {
	t.Helper()
	return runCrashScenarioForgetAt(t, sc, mode, total, nil)
}

// runCrashScenarioForgetAt 同 runCrashScenario；forget 里的时刻（从开始算）之前清空容器结束的记录（= 主控在那一刻重启过）
func runCrashScenarioForgetAt(t *testing.T, sc crashScenario, mode crashMode, total time.Duration, forget []time.Duration) crashRun {
	t.Helper()
	hideReadyTime := mode == crashWindowOnly
	start := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	m := newMergeEngine(t)
	m.clock = start.Add(-20 * time.Minute)
	m.scorer.SetClock(func() time.Time { return m.clock })
	m.engine.now = func() time.Time { return m.clock }
	if mode == crashCurrent {
		m.engine.crashes = baseline.NewCrashMemory()
	}
	var run crashRun
	m.SubscribeTransitions(func(tr aiops.IncidentTransition) {
		if tr.SubjectKey == crashSubject {
			run.changes = append(run.changes, crashChange{tr.Kind, m.clock.Sub(start)})
		}
	})
	for !m.clock.After(start.Add(total)) {
		if len(forget) > 0 && m.clock.Sub(start) >= forget[0] {
			forget = forget[1:]
			if m.engine.crashes != nil {
				m.engine.crashes = baseline.NewCrashMemory()
			}
		}
		if err := m.store.SetSnapshot(mergeCluster, sc.snapshot(start, m.clock, hideReadyTime)); err != nil {
			t.Fatal(err)
		}
		m.OnSnapshot(mergeCluster)
		if el := m.clock.Sub(start); el >= 0 {
			reason := ""
			for _, a := range m.anomalyCache[mergeCluster] {
				if a.EntityKey == crashPod && a.MetricName == containerAnomalyMetric && a.IsAnomaly {
					reason = a.Reason
				}
			}
			var r float64
			if er := m.scorer.GetEntityRiskMap(mergeCluster)[crashPod]; er != nil {
				r = er.RFinal
			}
			run.at = append(run.at, el)
			run.reason = append(run.reason, reason)
			run.risk = append(run.risk, r)
		}
		m.clock = m.clock.Add(crashInterval)
	}
	return run
}

// lastSignal 最后一轮有信号的时刻（从 from 起算的那一段里）；没有时 ok = false
func (r crashRun) lastSignal(from time.Duration) (time.Duration, bool) {
	var last time.Duration
	ok := false
	for i, at := range r.at {
		if at >= from && r.reason[i] != "" {
			last, ok = at, true
		}
	}
	return last, ok
}

// roundAtOrAfter at 当时或之后的第一轮
func roundAtOrAfter(at time.Duration) time.Duration {
	return (at + crashInterval - 1) / crashInterval * crashInterval
}

// firstQuiet from 起第一轮没有信号的时刻；一直有时 ok = false
func (r crashRun) firstQuiet(from time.Duration) (time.Duration, bool) {
	for i, at := range r.at {
		if at >= from && r.reason[i] == "" {
			return at, true
		}
	}
	return 0, false
}

func (r crashRun) changeAt(kind aiops.TransitionKind) (time.Duration, bool) {
	for _, c := range r.changes {
		if c.kind == kind {
			return c.at, true
		}
	}
	return 0, false
}

// crashLoop 反复崩溃：每次跑起来 15 秒后就绪，就绪 run 后又因内存超限结束；退避 10 秒起翻倍，最多 5 分钟（kubelet 的做法）
func crashLoop(run, until time.Duration) crashScenario {
	sc := crashScenario{readyDelay: 15 * time.Second}
	at, backoff := time.Duration(0), time.Duration(0)
	for at <= until {
		sc.crashes = append(sc.crashes, at)
		sc.backoff = append(sc.backoff, backoff)
		at += backoff + sc.readyDelay + run
		switch {
		case backoff == 0:
			backoff = 10 * time.Second
		case backoff < 5*time.Minute:
			backoff = min(backoff*2, 5*time.Minute)
		}
	}
	return sc
}

// 阳性对照：反复崩溃（每次重启后就绪一小会儿又崩）时，信号、风险与事件变化和只看 10 分钟窗口的做法逐轮相同，
// 照样升级
func TestCrashSignal_CrashLoopUnchanged(t *testing.T) {
	const total = 40 * time.Minute
	cases := []struct {
		name string
		run  time.Duration // 每次就绪后跑多久又崩
	}{
		{"就绪 1 分钟又崩", time.Minute},
		{"就绪 4 分半又崩", 4*time.Minute + 30*time.Second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sc := crashLoop(tc.run, total)
			got := runCrashScenario(t, sc, crashCurrent, total)
			want := runCrashScenario(t, sc, crashWindowOnly, total)
			if _, ok := want.changeAt(aiops.TransitionEscalated); !ok {
				t.Fatalf("对照组应升级，实际 %+v", want.changes)
			}
			if len(got.changes) != len(want.changes) {
				t.Fatalf("事件变化 = %+v，want %+v", got.changes, want.changes)
			}
			for i := range want.changes {
				if got.changes[i] != want.changes[i] {
					t.Errorf("第 %d 次变化 = %+v，want %+v", i, got.changes[i], want.changes[i])
				}
			}
			for i := range want.at {
				if got.reason[i] != want.reason[i] || got.risk[i] != want.risk[i] {
					t.Fatalf("%v：信号 %q 风险 %.4f，want 信号 %q 风险 %.4f", want.at[i], got.reason[i], got.risk[i], want.reason[i], want.risk[i])
				}
			}
			t.Logf("事件变化：%+v", got.changes)
		})
	}
}

// 只崩一次、15 秒后重新就绪并一直就绪：「刚崩溃过」在就绪满 5 分钟时结束（不等 10 分钟），不升级，事件早早进入恢复观察；
// 读不到就绪时刻的对照组照旧挂满 10 分钟、升级
func TestCrashSignal_SingleCrashStablyReadyEndsEarly(t *testing.T) {
	const total = 30 * time.Minute
	sc := crashScenario{crashes: []time.Duration{0}, readyDelay: 15 * time.Second}
	got := runCrashScenario(t, sc, crashCurrent, total)
	old := runCrashScenario(t, sc, crashWindowOnly, total)

	if _, ok := got.lastSignal(0); !ok {
		t.Fatal("崩溃后应有信号")
	}
	stableAt := sc.readyDelay + 5*time.Minute
	if end, ok := got.firstQuiet(0); !ok || end != roundAtOrAfter(stableAt) {
		t.Errorf("信号在 %v 结束（ok=%v），want 就绪满 5 分钟（%v）后的第一轮", end, ok, stableAt)
	}
	if got.reason[0] != "OOMKilled" {
		t.Errorf("崩溃那一轮的原因 = %q，want OOMKilled", got.reason[0])
	}
	if oldEnd, _ := old.lastSignal(0); oldEnd < 9*time.Minute+50*time.Second {
		t.Errorf("对照组信号最后一轮 = %v，want 挂满 10 分钟", oldEnd)
	}

	if _, ok := got.changeAt(aiops.TransitionCreated); !ok {
		t.Errorf("应建事件（警告），实际 %+v", got.changes)
	}
	if at, ok := got.changeAt(aiops.TransitionEscalated); ok {
		t.Errorf("不应升级，实际在 %v 升级（%+v）", at, got.changes)
	}
	rec, ok := got.changeAt(aiops.TransitionRecoveryStarted)
	if !ok || rec > 11*time.Minute {
		t.Errorf("应在 11 分钟内进入恢复观察，实际 %+v", got.changes)
	}
	if _, ok := old.changeAt(aiops.TransitionEscalated); !ok {
		t.Errorf("对照组应升级，实际 %+v", old.changes)
	}
	t.Logf("事件变化：%+v；对照组：%+v", got.changes, old.changes)
}

// 就绪中途掉过一次（没重启）：就绪从重新就绪那一刻重新计时，10 分钟内没就绪满 5 分钟的，信号照旧挂满 10 分钟
func TestCrashSignal_UnstableReadyKeepsWindow(t *testing.T) {
	const total = 15 * time.Minute
	sc := crashScenario{crashes: []time.Duration{0}, readyDelay: 15 * time.Second,
		notReady: [][2]time.Duration{{4 * time.Minute, 6 * time.Minute}}}
	got := runCrashScenario(t, sc, crashCurrent, total)
	old := runCrashScenario(t, sc, crashWindowOnly, total)
	for i := range old.at {
		if got.reason[i] != old.reason[i] {
			t.Fatalf("%v：信号 %q，want %q（与只看 10 分钟窗口相同）", old.at[i], got.reason[i], old.reason[i])
		}
	}
	if end, _ := got.lastSignal(0); end < 9*time.Minute+50*time.Second {
		t.Errorf("信号最后一轮 = %v，want 挂满 10 分钟", end)
	}
}

// 提前结束之后又崩了（两次相隔 8 分钟，在 RepeatCrashWindow 内）：信号照常重新出现，而且这一次是近期第二次，
// 不再提前结束，与只看 10 分钟窗口的做法一样挂满 10 分钟
func TestCrashSignal_CrashAgainAfterEarlyEnd(t *testing.T) {
	const total = 25 * time.Minute
	second := 8 * time.Minute
	sc := crashScenario{crashes: []time.Duration{0, second}, backoff: []time.Duration{0, 10 * time.Second}, readyDelay: 15 * time.Second}
	got := runCrashScenario(t, sc, crashCurrent, total)
	old := runCrashScenario(t, sc, crashWindowOnly, total)
	quiet, ok := got.firstQuiet(0)
	if !ok || quiet >= second {
		t.Fatalf("第一次的信号应在第二次崩溃前结束，第一轮没有信号的是 %v（ok=%v）", quiet, ok)
	}
	for i, at := range got.at {
		if at == second && got.reason[i] == "" {
			t.Errorf("第二次崩溃那一轮（%v）应重新有信号", at)
		}
		if at >= second && got.reason[i] != old.reason[i] {
			t.Errorf("%v：信号 %q，want %q（近期第二次，与只看 10 分钟窗口相同）", at, got.reason[i], old.reason[i])
		}
	}
	if end, ok := got.firstQuiet(second); !ok || end != second+baseline.RecentCrashWindow+crashInterval {
		t.Errorf("第二次的信号在 %v 结束（ok=%v），want 挂满 10 分钟（%v）", end, ok, second+baseline.RecentCrashWindow+crashInterval)
	}
}

// 两次崩溃相隔超过 RepeatCrashWindow（31 分钟）：第二次按只崩一次算，就绪满 5 分钟又提前结束；
// 与不记之前结束的做法逐轮相同
func TestCrashSignal_CrashAgainAfterLongGapEndsEarly(t *testing.T) {
	const total = 45 * time.Minute
	second := 31 * time.Minute
	sc := crashScenario{crashes: []time.Duration{0, second}, backoff: []time.Duration{0, 10 * time.Second}, readyDelay: 15 * time.Second}
	got := runCrashScenario(t, sc, crashCurrent, total)
	forgot := runCrashScenario(t, sc, crashNoMemory, total)
	assertSameRun(t, got, forgot)
	stableAt := second + 10*time.Second + sc.readyDelay + baseline.RecentCrashStableReady
	if end, ok := got.firstQuiet(second); !ok || end != roundAtOrAfter(stableAt) {
		t.Errorf("第二次的信号在 %v 结束（ok=%v），want 就绪满 5 分钟（%v）后的第一轮", end, ok, stableAt)
	}
}

// 只崩一次：记不记之前的结束，信号、风险与事件变化逐轮相同（仍在就绪满 5 分钟时结束、不升级）
func TestCrashSignal_SingleCrashSameWithMemory(t *testing.T) {
	const total = 30 * time.Minute
	sc := crashScenario{crashes: []time.Duration{0}, readyDelay: 15 * time.Second}
	got := runCrashScenario(t, sc, crashCurrent, total)
	assertSameRun(t, got, runCrashScenario(t, sc, crashNoMemory, total))
	if at, ok := got.changeAt(aiops.TransitionEscalated); ok {
		t.Errorf("只崩一次不应升级，实际在 %v 升级", at)
	}
}

// 主控重启（结束的记录清空）后看到的第一次结束按只崩一次算：在第二次崩溃的信号还挂着时重启，
// 这一段与不记之前结束的做法相同、提前结束；之后的第三次与重启后看到的那一次相隔不到 30 分钟，又不提前结束
func TestCrashSignal_RestartForgetsEarlierCrashes(t *testing.T) {
	const total = 30 * time.Minute
	sc := crashLoop(7*time.Minute, total)
	restartAt := sc.crashes[1] + 30*time.Second
	got := runCrashScenarioForgetAt(t, sc, crashCurrent, total, []time.Duration{restartAt})
	forgot := runCrashScenario(t, sc, crashNoMemory, total)
	for i, at := range got.at {
		if at < sc.crashes[2] && got.reason[i] != forgot.reason[i] {
			t.Fatalf("%v：信号 %q，want %q（重启后第一次看到的结束按只崩一次算）", at, got.reason[i], forgot.reason[i])
		}
	}
	if quiet, ok := got.firstQuiet(sc.crashes[1]); !ok || quiet >= sc.crashes[2] {
		t.Errorf("重启后看到的那一次应提前结束，第一轮没有信号的是 %v（ok=%v）", quiet, ok)
	}
	if quiet, ok := got.firstQuiet(sc.crashes[2]); ok && quiet < sc.crashes[3] {
		t.Errorf("第三次与上一次相隔不到 30 分钟，不应提前结束（%v 没有信号）", quiet)
	}
}

// assertSameRun 两次运行逐轮相同：信号原因、Pod 风险、主体的事件变化
func assertSameRun(t *testing.T, got, want crashRun) {
	t.Helper()
	for i := range want.at {
		if got.reason[i] != want.reason[i] || got.risk[i] != want.risk[i] {
			t.Fatalf("%v：信号 %q 风险 %.4f，want 信号 %q 风险 %.4f", want.at[i], got.reason[i], got.risk[i], want.reason[i], want.risk[i])
		}
	}
	if len(got.changes) != len(want.changes) {
		t.Fatalf("事件变化 = %+v，want %+v", got.changes, want.changes)
	}
	for i := range want.changes {
		if got.changes[i] != want.changes[i] {
			t.Errorf("第 %d 次变化 = %+v，want %+v", i, got.changes[i], want.changes[i])
		}
	}
}

// 事件风险已回落、在确认中时读得到回落的时刻（源头恢复通知写「已回落，确认中」用，与事件页同一个判断）：
// 只崩一次的事件在信号结束后、进入恢复观察前是；信号还在时、别的事件号不是
func TestIncidentClearingSince(t *testing.T) {
	start := time.Date(2026, 12, 6, 0, 0, 0, 0, time.UTC)
	sc := crashScenario{crashes: []time.Duration{0}, readyDelay: 15 * time.Second}
	m := newMergeEngine(t)
	m.clock = start.Add(-20 * time.Minute)
	m.scorer.SetClock(func() time.Time { return m.clock })
	m.engine.now = func() time.Time { return m.clock }
	var incidentID string
	m.SubscribeTransitions(func(tr aiops.IncidentTransition) {
		if tr.Kind == aiops.TransitionCreated && tr.SubjectKey == crashSubject {
			incidentID = tr.IncidentID
		}
	})
	feedUntil := func(end time.Duration) {
		for !m.clock.After(start.Add(end)) {
			if err := m.store.SetSnapshot(mergeCluster, sc.snapshot(start, m.clock, false)); err != nil {
				t.Fatal(err)
			}
			m.OnSnapshot(mergeCluster)
			m.clock = m.clock.Add(crashInterval)
		}
	}
	feedUntil(4 * time.Minute)
	if incidentID == "" {
		t.Fatal("应已建事件")
	}
	if _, ok := m.IncidentClearingSince(mergeCluster, crashSubject, incidentID); ok {
		t.Error("信号还在时不应在确认中")
	}
	feedUntil(8 * time.Minute)
	since, ok := m.IncidentClearingSince(mergeCluster, crashSubject, incidentID)
	if want := start.Add(roundAtOrAfter(sc.readyDelay + 5*time.Minute)); !ok || !since.Equal(want) {
		t.Errorf("回落时刻 = %v（ok=%v），want %v", since, ok, want)
	}
	if _, ok := m.IncidentClearingSince(mergeCluster, crashSubject, "inc-other"); ok {
		t.Error("别的事件号不应在确认中")
	}
}

// 慢的反复崩溃（每次就绪 5～10 分钟又崩）：第一次就绪满 5 分钟时信号提前结束；第二次崩溃起是近期第二次，不再提前结束，
// 升级不晚于第二次崩溃 + 8 分钟。对照：不记之前结束的做法不会更早
func TestCrashSignal_SlowCrashLoopEscalatesFromSecondCrash(t *testing.T) {
	const total = 60 * time.Minute
	cases := []struct {
		name string
		run  time.Duration
	}{
		{"就绪 7 分钟又崩", 7 * time.Minute},
		{"就绪 9 分半又崩", 9*time.Minute + 30*time.Second},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			sc := crashLoop(tc.run, total)
			got := runCrashScenario(t, sc, crashCurrent, total)
			forgot := runCrashScenario(t, sc, crashNoMemory, total)
			old := runCrashScenario(t, sc, crashWindowOnly, total)
			at, ok := got.changeAt(aiops.TransitionEscalated)
			if !ok {
				t.Fatalf("%v 内应升级，实际 %+v", total, got.changes)
			}
			if limit := sc.crashes[1] + 8*time.Minute; at > limit {
				t.Errorf("升级在 %v，want 不晚于第二次崩溃（%v）+ 8 分钟", at, sc.crashes[1])
			}
			if rec, ok := got.changeAt(aiops.TransitionRecoveryStarted); ok && rec < at {
				t.Errorf("升级之前不应进恢复观察（%v）", rec)
			}
			forgotAt, _ := forgot.changeAt(aiops.TransitionEscalated)
			oldAt, _ := old.changeAt(aiops.TransitionEscalated)
			if forgotAt < at { // 起来得快的，升级的计时容得下，两种一样早
				t.Errorf("对照：不记之前结束时升级在 %v，不应早于现在的 %v", forgotAt, at)
			}
			t.Logf("崩溃时刻 %v；升级 %v（不记之前结束 %v，只看 10 分钟窗口 %v）；事件变化：%+v", sc.crashes[:4], at, forgotAt, oldAt, got.changes)
		})
	}
}

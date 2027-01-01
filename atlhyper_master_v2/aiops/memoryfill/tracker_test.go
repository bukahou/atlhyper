package memoryfill

import (
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// played 一个工作负载照 pods 给的样子放：每份快照里有哪些 Pod
type played struct {
	*Tracker
	at time.Time
}

func (p *played) run(d time.Duration, pods func(at time.Time) []cluster.Pod) (last []Finding) {
	for end := p.at.Add(d); p.at.Before(end); p.at = p.at.Add(testStep) {
		last = p.Observe("c1", &cluster.ClusterSnapshot{Pods: pods(p.at)}, testOwners, p.at)
	}
	return last
}

// leaking 从 testStart 起八小时从两成涨到上限
func leaking(name string, limit float64) func(at time.Time) []cluster.Pod {
	return func(at time.Time) []cluster.Pod {
		return []cluster.Pod{testPod(name, 0.2+0.8*at.Sub(testStart).Hours()/8, limit)}
	}
}

// 说了之后怎么算结束：每一种各说各的，恢复时照着写
func TestTracker_Ends(t *testing.T) {
	t.Parallel()
	const said = 7*time.Hour + 30*time.Minute
	held := 0.2 + 0.8*said.Hours()/8
	for name, c := range map[string]struct {
		after func(at time.Time) []cluster.Pod
		lasts time.Duration
		want  aiops.MemoryEnd
	}{
		"不再涨了": {func(time.Time) []cluster.Pod { return []cluster.Pod{testPod("db-0", held, 1)} }, 4 * time.Hour,
			aiops.MemoryEnd{Reason: aiops.MemoryStoppedRising, OldLimitBytes: testLimit, LimitBytes: testLimit}},
		"落下来了": {func(time.Time) []cluster.Pod { return []cluster.Pod{testPod("db-0", 0.4, 1)} }, 15 * time.Minute,
			aiops.MemoryEnd{Reason: aiops.MemoryStoppedRising, OldLimitBytes: testLimit, LimitBytes: testLimit}},
		"涨得慢多了": {func(at time.Time) []cluster.Pod {
			return []cluster.Pod{testPod("db-0", held+0.001*at.Sub(testStart.Add(said)).Hours(), 1)}
		}, 4 * time.Hour, aiops.MemoryEnd{Reason: aiops.MemoryStoppedRising, OldLimitBytes: testLimit, LimitBytes: testLimit}},
		"一直没有读数": {func(time.Time) []cluster.Pod {
			pod := testPod("db-0", 0.9, 1)
			pod.Status.MemoryUsage = ""
			return []cluster.Pod{pod}
		}, 4 * time.Hour, aiops.MemoryEnd{Reason: aiops.MemoryNoData, OldLimitBytes: testLimit, LimitBytes: testLimit}},
		"容器重启": {func(at time.Time) []cluster.Pod {
			pod := testPod("db-0", 0.2, 1)
			pod.Containers[0].RestartCount, pod.Containers[0].LastTerminationReason, pod.Containers[0].LastTerminationTime = 1, "Error", testStart.Add(said).Format(time.RFC3339)
			return []cluster.Pod{pod}
		}, 4 * time.Minute, aiops.MemoryEnd{Reason: aiops.MemoryRestarted, OldLimitBytes: testLimit, LimitBytes: testLimit}},
		"到了上限被终止": {func(at time.Time) []cluster.Pod {
			pod := testPod("db-0", 0.2, 1)
			pod.Containers[0].RestartCount, pod.Containers[0].LastTerminationReason, pod.Containers[0].LastTerminationTime = 1, aiops.ReasonOOMKilled, testStart.Add(said).Format(time.RFC3339)
			return []cluster.Pod{pod}
		}, 4 * time.Minute, aiops.MemoryEnd{Reason: aiops.MemoryKilled, OldLimitBytes: testLimit, LimitBytes: testLimit}},
		"换了新的 Pod": {func(time.Time) []cluster.Pod { return []cluster.Pod{testPod("db-1", 0.2, 1)} }, 4 * time.Minute,
			aiops.MemoryEnd{Reason: aiops.MemoryRestarted, OldLimitBytes: testLimit, LimitBytes: testLimit}},
		"换了新的 Pod，上限调高了": {func(time.Time) []cluster.Pod { return []cluster.Pod{testPod("db-1", 0.2, 2)} }, 4 * time.Minute,
			aiops.MemoryEnd{Reason: aiops.MemoryLimitRaised, OldLimitBytes: testLimit, LimitBytes: 2 * testLimit}},
		"先没了旧的，过一会儿新的才起来，上限调高了": {func(at time.Time) []cluster.Pod {
			if at.Before(testStart.Add(said + 10*time.Minute)) {
				return nil
			}
			return []cluster.Pod{testPod("db-1", 0.2, 2)}
		}, 20 * time.Minute, aiops.MemoryEnd{Reason: aiops.MemoryLimitRaised, OldLimitBytes: testLimit, LimitBytes: 2 * testLimit}},
		"不重启就调高了上限": {func(time.Time) []cluster.Pod { return []cluster.Pod{testPod("db-0", held, 1.5)} }, 4 * time.Minute,
			aiops.MemoryEnd{Reason: aiops.MemoryLimitRaised, OldLimitBytes: testLimit, LimitBytes: testLimit * 3 / 2}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			p := &played{NewTracker(), testStart}
			if found := p.run(said, leaking("db-0", 1)); len(found) != 1 || found[0].Subject != "shop/statefulset/db" {
				t.Fatalf("七个半小时时应在说：%+v", found)
			}
			if e := p.EndOf("c1", "shop/statefulset/db"); e != nil {
				t.Fatalf("还在涨，不该算结束：%+v", e)
			}
			if found := p.run(c.lasts, c.after); len(found) != 0 {
				t.Fatalf("应该结束了：%s", found[0].Memory.Words())
			}
			got := p.EndOf("c1", "shop/statefulset/db")
			if got == nil {
				t.Fatal("没记下怎么结束的")
			}
			if c.want.Container, c.want.At = "db", got.At; *got != c.want {
				t.Errorf("记成 %+v，应是 %+v", *got, c.want)
			}
		})
	}
}

// 认出来时一刻钟之内就要满了的不提前说：来不及处理，等真的被终止时那一条说
func TestTracker_TooLate(t *testing.T) {
	t.Parallel()
	for hours, told := range map[float64]bool{3.4: false, 8: true} {
		p := &played{NewTracker(), testStart}
		said := false
		for p.at.Before(testStart.Add(time.Duration(hours * float64(time.Hour)))) {
			said = len(p.run(testStep, func(at time.Time) []cluster.Pod {
				return []cluster.Pod{testPod("db-0", 0.1+0.9*at.Sub(testStart).Hours()/hours, 1)}
			})) > 0 || said
		}
		if said != told {
			t.Errorf("%.1f 小时涨满：说了没有 = %v，应为 %v", hours, said, told)
		}
	}
}

// 几个 Pod 一起漏的算一处，写最先到的那个；其中一个重启了，别的还在涨的不算结束
func TestTracker_SeveralPods(t *testing.T) {
	t.Parallel()
	p := &played{NewTracker(), testStart}
	both := func(at time.Time) []cluster.Pod {
		return append(leaking("db-0", 1)(at), testPod("db-1", 0.1+0.8*at.Sub(testStart).Hours()/8, 1))
	}
	found := p.run(8*time.Hour, both)
	if len(found) != 1 || found[0].Memory.Pods != 2 || found[0].Memory.Pod != "db-0" {
		t.Fatalf("应只有一处、两个 Pod、写先到的 db-0：%+v", found)
	}
	found = p.run(10*time.Minute, func(at time.Time) []cluster.Pod { return both(at)[1:] })
	if len(found) != 1 || found[0].Memory.Pods != 1 || found[0].Memory.Pod != "db-1" {
		t.Errorf("还有一个在涨：%+v", found)
	}
}

// 说过一次之后重启、又快满：一天之内不再说（主控重启过也记得）；换了镜像的重新说
func TestTracker_OnceADay(t *testing.T) {
	t.Parallel()
	for name, image := range map[string]string{"只是重启": "app:1", "换了镜像": "app:2"} {
		p := &played{NewTracker(), testStart}
		round := func(from time.Time, image string) func(at time.Time) []cluster.Pod {
			return func(at time.Time) []cluster.Pod {
				pod := testPod("db-0", 0.2+0.8*at.Sub(from).Hours()/8, 1)
				pod.Summary.CreatedAt, pod.Containers[0].Image = from, image
				return []cluster.Pod{pod}
			}
		}
		if found := p.run(7*time.Hour+30*time.Minute, round(testStart, "app:1")); len(found) != 1 || found[0].Quiet {
			t.Fatalf("%s：第一次应该说：%+v", name, found)
		}
		data, err := p.Snapshot(p.at, true)
		if err != nil {
			t.Fatal(err)
		}
		p.Tracker = NewTracker()
		if err := p.Restore("c1", data["c1"]); err != nil {
			t.Fatal(err)
		}
		if found := p.run(7*time.Hour+30*time.Minute, round(p.at, image)); len(found) != 1 || found[0].Quiet != (image == "app:1") {
			t.Errorf("%s：第二次：%+v", name, found)
		}
	}
}

// 有几个容器的 Pod：各看各的上限与用量；旧版 Agent 不带各容器的用量，不判
func TestTracker_SeveralContainers(t *testing.T) {
	t.Parallel()
	for _, withUsage := range []bool{true, false} {
		p := &played{NewTracker(), testStart}
		found := p.run(7*time.Hour+30*time.Minute, func(at time.Time) []cluster.Pod {
			pods := leaking("db-0", 1)(at)
			side := cluster.PodContainerDetail{Name: "proxy", State: "running", Limits: map[string]string{"memory": "4Gi"}}
			if withUsage {
				pods[0].Containers[0].MemoryUsage, side.MemoryUsage = pods[0].Status.MemoryUsage, "100Mi"
			}
			pods[0].Containers = append(pods[0].Containers, side)
			return pods
		})
		if withUsage != (len(found) == 1) {
			t.Errorf("带各容器的用量 = %v：%+v", withUsage, found)
		}
	}
}

// 跑完就没的（Job、定时任务的 Pod）不看
func TestTracker_SkipsJobs(t *testing.T) {
	t.Parallel()
	tr := NewTracker()
	for up := time.Duration(0); up < 8*time.Hour; up += testStep {
		snap := &cluster.ClusterSnapshot{Pods: leaking("db-0", 1)(testStart.Add(up))}
		if found := tr.Observe("c1", snap, map[string]string{"shop/pod/db-0": "shop/cronjob/nightly"}, testStart.Add(up)); len(found) > 0 {
			t.Fatal("定时任务的不该说")
		}
	}
}

// 没采到 Pod 的那几份：在说的接着说（标成没有新证据），不当成 Pod 没了
func TestTracker_PodsNotCollected(t *testing.T) {
	t.Parallel()
	p := &played{NewTracker(), testStart}
	p.run(7*time.Hour+30*time.Minute, leaking("db-0", 1))
	found := p.Observe("c1", &cluster.ClusterSnapshot{StaleKinds: []cluster.StaleKind{{Kind: cluster.StaleKindPods}}}, testOwners, p.at)
	if len(found) != 1 || !found[0].Held {
		t.Errorf("应接着说：%+v", found)
	}
}

// 落库再读回来：在说的接着说；还没说的接着数，不从头等
func TestTracker_SaveAndRestore(t *testing.T) {
	t.Parallel()
	for _, before := range []time.Duration{4 * time.Hour, 7*time.Hour + 30*time.Minute} {
		p := &played{NewTracker(), testStart}
		p.run(before, leaking("db-0", 1))
		data, err := p.Snapshot(p.at, true)
		if err != nil {
			t.Fatal(err)
		}
		if again, _ := p.Snapshot(p.at.Add(time.Minute), false); len(again) != 0 {
			t.Error("没到点、没有新开的，不该再写")
		}
		next := &played{NewTracker(), p.at.Add(3 * time.Minute)}
		if err := next.Restore("c1", data["c1"]); err != nil {
			t.Fatal(err)
		}
		if before > 7*time.Hour {
			if found := next.run(testStep, leaking("db-0", 1)); len(found) != 1 {
				t.Error("重启前在说的，重启后第一份就该接着说")
			}
		}
		if found := next.run(testStart.Add(7*time.Hour+30*time.Minute).Sub(next.at), leaking("db-0", 1)); before < 7*time.Hour && len(found) != 1 {
			t.Error("重启前攒的几个小时应该接得上")
		}
	}
	if err := NewTracker().Restore("c1", []byte("不是压缩过的")); err == nil {
		t.Error("读不了的要报错")
	}
}

// 一万个容器一份快照花多少、占多少内存、落一次库多大：go test -bench Observe -benchmem
func BenchmarkObserve_TenThousandContainers(b *testing.B) {
	const containers = 10000
	tr, owners := NewTracker(), make(map[string]string, containers)
	snap := &cluster.ClusterSnapshot{Pods: make([]cluster.Pod, containers)}
	for i := range snap.Pods {
		snap.Pods[i] = testPod(fmt.Sprintf("app-%d", i), 0.5, 1)
		owners["shop/pod/"+snap.Pods[i].Summary.Name] = fmt.Sprintf("shop/deployment/app-%d", i/3)
	}
	at := testStart
	round := func() {
		for i := range snap.Pods { // 十分之一一直在涨，其余小幅起落
			ratio := 0.5 + 0.01*float64((i+int(at.Unix()/60))%7)
			if i%10 == 0 {
				ratio += 0.004 * at.Sub(testStart).Hours()
			}
			snap.Pods[i].Status.MemoryUsage = fmt.Sprint(int64(ratio * testLimit))
		}
	}
	for ; at.Before(testStart.Add(26 * time.Hour)); at = at.Add(Cell) {
		round()
		tr.Observe("c1", snap, owners, at)
	}
	data, err := tr.Snapshot(at, true)
	if err != nil {
		b.Fatal(err)
	}
	b.Run("同一格里的一份", func(b *testing.B) {
		for b.Loop() {
			tr.Observe("c1", snap, owners, at)
		}
	})
	b.Run("满了一格的一份", func(b *testing.B) {
		b.ReportMetric(float64(len(data["c1"])), "落库字节")
		for b.Loop() {
			at = at.Add(Cell)
			tr.Observe("c1", snap, owners, at)
		}
	})
	b.Run("落库", func(b *testing.B) {
		for b.Loop() {
			if _, err := tr.Snapshot(at, true); err != nil {
				b.Fatal(err)
			}
		}
	})
}

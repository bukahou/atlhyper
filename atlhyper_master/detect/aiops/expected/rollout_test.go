package expected

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

type expectCase struct {
	name     string
	snap     *cluster.ClusterSnapshot
	rollouts *fakeRollouts
	q        aiops.InterruptionQuery
	until    time.Time // 零 = 不是计划内
	notReady bool
}

func runExpect(t *testing.T, cases []expectCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			j := NewRolloutJudge(&fakeSnaps{snap: c.snap}, nil)
			if c.rollouts != nil {
				j.rollouts = c.rollouts
			}
			e, err := j.Expect(context.Background(), c.q)
			if c.notReady {
				if !errors.Is(err, aiops.ErrInterruptionNotReady) {
					t.Fatalf("应当先等，得到 %+v, %v", e, err)
				}
				return
			}
			if err != nil {
				t.Fatal(err)
			}
			if c.until.IsZero() != (e == nil) || (e != nil && !e.Until.Equal(c.until)) {
				t.Fatalf("要 %v，得到 %+v", c.until, e)
			}
		})
	}
}

func edit(snap *cluster.ClusterSnapshot, f func(*cluster.ClusterSnapshot)) *cluster.ClusterSnapshot {
	f(snap)
	return snap
}

func TestExpect_Deployment(t *testing.T) {
	// 真实的一次：新 ReplicaSet 建立前几秒开始打不开，新主控在完成 49 秒后才判到
	broke, now := at(-5), at(66)
	runExpect(t, []expectCase{
		{name: "停旧起新、发布刚完成", snap: released(at(60)), q: unreachable(broke, now), until: at(17 + 120)},
		{name: "还在发布：截止到发布的期限", snap: inProgress(at(60)), q: unreachable(broke, now), until: at(-30 + 600)},
		{name: "滚动更新不该断", snap: edit(released(at(60)), func(s *cluster.ClusterSnapshot) { s.Deployments[0].Spec.Strategy.Type = "RollingUpdate" }), q: unreachable(broke, now)},
		{name: "断得比开始停还早", snap: released(at(60)), q: unreachable(at(-31), now)},
		{name: "完成后 2 分钟之内断的", snap: released(at(130)), q: unreachable(at(100), at(130)), until: at(17 + 120)},
		{name: "完成满 2 分钟后才断的", snap: released(at(300)), q: unreachable(at(17+121), at(300))},
		{name: "这段时间没有发布", snap: released(at(7200)), q: unreachable(at(7000), at(7100))},
		{name: "判到时已经完成满 2 分钟、还断着", snap: released(at(150)), q: unreachable(broke, at(17+120))},
		{name: "超过期限还没完成", snap: inProgress(at(580)), q: unreachable(broke, at(571))},
		{name: "发布失败", snap: edit(inProgress(at(60)), func(s *cluster.ClusterSnapshot) {
			s.Deployments[0].Status.Conditions = []cluster.DeploymentCondition{progressing(reasonDeadlineExceeded, at(50))}
		}), q: unreachable(broke, now)},
		{name: "建不出 Pod", snap: edit(inProgress(at(60)), func(s *cluster.ClusterSnapshot) {
			s.Deployments[0].Status.Conditions = append(s.Deployments[0].Status.Conditions, cluster.DeploymentCondition{Type: conditionReplicaFail, Status: "True", LastUpdateTime: at(2)})
		}), q: unreachable(broke, now)},
		{name: "上一次发布的失败不算这一次的", snap: edit(inProgress(at(60)), func(s *cluster.ClusterSnapshot) {
			s.Deployments[0].Status.Conditions = []cluster.DeploymentCondition{progressing(reasonDeadlineExceeded, at(-600))}
		}), q: unreachable(broke, now), until: at(-30 + 600)},
		{name: "暂停的不会自己停旧起新", snap: edit(released(at(60)), func(s *cluster.ClusterSnapshot) { s.Deployments[0].Summary.Paused = true }), q: unreachable(broke, now)},
		{name: "手动缩到 0", snap: edit(released(at(60)), func(s *cluster.ClusterSnapshot) {
			s.Deployments[0].Spec.Replicas = i32(0)
			s.ReplicaSets[1].Replicas = 0
			s.Pods = nil
		}), q: unreachable(broke, now)},
		{name: "不知道从什么时候开始断的", snap: released(at(60)), q: unreachable(time.Time{}, now)},
		{name: "旧版 Agent 不报版本号", snap: edit(released(at(60)), func(s *cluster.ClusterSnapshot) { s.ReplicaSets[0].Revision, s.ReplicaSets[1].Revision = "", "" }), q: unreachable(broke, now)},
		{name: "工作负载不可用，主体就是它", snap: inProgress(at(180)), q: aiops.InterruptionQuery{ClusterID: "c1", Subject: "shop/deployment/checkout",
			Signal: aiops.SignalUnavailable, BrokeAt: at(2), State: aiops.InterruptionDown, Now: at(180)}, until: at(-30 + 600)},
	})
}

// 旧的正在停、新的还没建：Progressing 还是上一次发布的「完成」，只能看正在删除的旧 Pod
func TestExpect_WhileOldPodsAreStopping(t *testing.T) {
	stopping := func(pods ...cluster.Pod) *cluster.ClusterSnapshot {
		snap := released(at(-1))
		snap.Deployments[0].Status.Conditions = []cluster.DeploymentCondition{progressing(reasonNewRSAvailable, t0.Add(-time.Hour))}
		snap.ReplicaSets, snap.Pods = snap.ReplicaSets[:1], pods
		return snap
	}
	old := pod("ReplicaSet", "checkout-old", "checkout-old-a", t0.Add(-time.Hour))
	runExpect(t, []expectCase{
		{name: "从发起删除算起", snap: stopping(deleting(old, at(-20))), q: unreachable(at(-15), at(-1)), until: at(-20 + 600)},
		{name: "旧的已经没了、新的还没建：先等", snap: stopping(), q: unreachable(at(-15), at(-1)), notReady: true},
		{name: "控制器还没看到改动：先等", snap: edit(released(at(-1)), func(s *cluster.ClusterSnapshot) { s.Deployments[0].Summary.Generation = 8 }), q: unreachable(at(-15), at(-1)), notReady: true},
	})
}

// 主控重启后的第一轮：快照在、没到、是出问题之前取的
func TestExpect_FirstRoundAfterRestart(t *testing.T) {
	before := released(at(-6)) // 发布之前取的：还是上一次发布的样子
	before.Deployments[0].Status.Conditions = []cluster.DeploymentCondition{progressing(reasonNewRSAvailable, t0.Add(-time.Hour))}
	before.ReplicaSets = before.ReplicaSets[:1]
	before.ReplicaSets[0].Replicas, before.ReplicaSets[0].AvailableReplicas = 1, 1
	before.Pods = []cluster.Pod{ready(pod("ReplicaSet", "checkout-old", "checkout-old-a", t0.Add(-time.Hour)), t0.Add(-time.Hour))}
	reused := released(at(60))
	reused.StaleKinds = []cluster.StaleKind{{Kind: cluster.StaleKindReplicaSets, LastSuccessAt: at(-6)}}
	reused.ReplicaSets = before.ReplicaSets
	q := unreachable(at(-5), at(66))
	runExpect(t, []expectCase{
		{name: "快照在", snap: released(at(60)), q: q, until: at(17 + 120)},
		{name: "快照没到", snap: nil, q: q, notReady: true},
		{name: "快照是出问题之前取的", snap: before, q: q, notReady: true},
		{name: "只有 ReplicaSet 是沿用的", snap: reused, q: q, notReady: true},
	})
}

// 回滚复用旧的 ReplicaSet：它的创建时刻不是这一次的，用变更记录里模板变化的时刻
func TestExpect_Rollback(t *testing.T) {
	rolledBack := func() *cluster.ClusterSnapshot {
		snap := released(at(60))
		// 版本号 320 的是两小时前建的那个；条件没有更新（还是上一次发布的）
		snap.ReplicaSets = []cluster.ReplicaSet{rs("checkout", "checkout-old", "320", t0.Add(-2*time.Hour), 1, 1), rs("checkout", "checkout-new", "319", t0.Add(-time.Hour), 0, 0)}
		snap.Deployments[0].Status.Conditions = []cluster.DeploymentCondition{progressing(reasonNewRSAvailable, t0.Add(-time.Hour))}
		snap.Pods = []cluster.Pod{ready(pod("ReplicaSet", "checkout-old", "checkout-old-b", t0), at(17))}
		return snap
	}
	key, q := "shop/deployment/checkout", unreachable(at(-5), at(66))
	runExpect(t, []expectCase{
		{name: "变更记录里有这一次", snap: rolledBack(), rollouts: &fakeRollouts{at: map[string]time.Time{key: at(4)}}, q: q, until: at(17 + 120)},
		{name: "变更记录里没有：定不准，当正常故障", snap: rolledBack(), rollouts: &fakeRollouts{}, q: q},
	})
	if e, err := NewRolloutJudge(&fakeSnaps{snap: rolledBack()}, &fakeRollouts{err: errRead}).Expect(context.Background(), q); e != nil || err == nil {
		t.Errorf("读变更记录失败：返回错误、不认，得到 %+v, %v", e, err)
	}
}

// 一个域名几个后端：全部都在做这种发布才算
func TestExpect_SeveralBackends(t *testing.T) {
	two := func(strategy string, created time.Time) *cluster.ClusterSnapshot {
		snap := released(at(60))
		snap.Routes[0].Backends = []string{"shop/cart", "shop/checkout"}
		snap.Services = append(snap.Services, service("cart"))
		snap.Deployments = append(snap.Deployments, deployment("cart", strategy, progressing(reasonNewRSAvailable, created.Add(30*time.Second))))
		snap.ReplicaSets = append(snap.ReplicaSets, rs("cart", "cart-new", "4", created, 1, 1))
		return snap
	}
	q := unreachable(at(-5), at(66))
	runExpect(t, []expectCase{
		{name: "两个都在做，截止取晚的", snap: two(strategyRecreate, at(5)), q: q, until: at(5 + 30 + 120)},
		{name: "另一个是滚动更新", snap: two("RollingUpdate", at(5)), q: q},
		{name: "另一个这段时间没有发布", snap: two(strategyRecreate, t0.Add(-time.Hour)), q: q},
		{name: "另一个后端认不出工作负载", snap: edit(two(strategyRecreate, at(5)), func(s *cluster.ClusterSnapshot) { s.Services = s.Services[:1] }), q: q},
	})
}

// StatefulSet / DaemonSet：只有一个副本在服务才算；状态里没有时刻，起止从 Pod 上取，还要有发布的依据
func TestExpect_SoleReplica(t *testing.T) {
	sts := func(replicas int32, current, update string, pods ...cluster.Pod) *cluster.ClusterSnapshot {
		snap := released(at(60))
		snap.Deployments, snap.ReplicaSets, snap.Pods = nil, nil, pods
		snap.StatefulSets = []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Name: "checkout", Namespace: "shop"},
			Spec: cluster.StatefulSetSpec{Replicas: i32(replicas)}, Status: cluster.StatefulSetStatus{CurrentRevision: current, UpdateRevision: update}}}
		return snap
	}
	fresh := ready(pod("StatefulSet", "checkout", "checkout-0", t0), at(17))
	q, recorded := unreachable(at(-5), at(66)), &fakeRollouts{at: map[string]time.Time{"shop/statefulset/checkout": at(-20)}}
	runExpect(t, []expectCase{
		{name: "正在换版本", snap: sts(1, "a", "b", pod("StatefulSet", "checkout", "checkout-0", t0)), q: q, until: at(-30 + 600)},
		{name: "旧的正在停", snap: sts(1, "a", "b", deleting(pod("StatefulSet", "checkout", "checkout-0", t0.Add(-time.Hour)), at(-10))), q: q, until: at(-10 + 600)},
		{name: "已换完，变更记录里有这次发布", snap: sts(1, "b", "b", fresh), rollouts: recorded, q: q, until: at(17 + 120)},
		{name: "换过 Pod 但没有发布（被驱逐、被删）", snap: sts(1, "b", "b", fresh), rollouts: &fakeRollouts{}, q: q},
		{name: "几个副本：换的时候不该断", snap: sts(3, "a", "b", pod("StatefulSet", "checkout", "checkout-0", t0)), q: q},
	})

	ds := func(desired, updated int32, surge string) *cluster.ClusterSnapshot {
		snap := sts(1, "a", "b", pod("DaemonSet", "checkout", "checkout-x", t0))
		snap.StatefulSets = nil
		snap.DaemonSets = []cluster.DaemonSet{{Summary: cluster.DaemonSetSummary{Name: "checkout", Namespace: "shop"},
			Spec:   cluster.DaemonSetSpec{UpdateStrategy: &cluster.UpdateStrategy{Type: "RollingUpdate", MaxUnavailable: "1", MaxSurge: surge}},
			Status: cluster.DaemonSetStatus{DesiredNumberScheduled: desired, UpdatedNumberScheduled: updated}}}
		return snap
	}
	runExpect(t, []expectCase{
		{name: "DaemonSet 只在一个节点上", snap: ds(1, 0, "0"), q: q, until: at(-30 + 600)},
		{name: "DaemonSet 在几个节点上", snap: ds(3, 1, "0"), q: q},
		{name: "DaemonSet 先起新的再停旧的", snap: ds(1, 0, "1"), q: q},
	})
}

func TestReview_Rollout(t *testing.T) {
	broke := at(-5)
	e := aiops.ExpectedInterruption{Kind: aiops.ExpectedKindRollout, Ref: `["shop/Deployment/checkout"]`, Label: "checkout", Until: at(-30 + 600)}
	failed := edit(inProgress(at(100)), func(s *cluster.ClusterSnapshot) {
		s.Deployments[0].Status.Conditions = []cluster.DeploymentCondition{progressing(reasonDeadlineExceeded, at(90))}
	})
	again := released(at(420)) // 5 分钟后又发布了一次
	again.ReplicaSets = append(again.ReplicaSets, rs("checkout", "checkout-newer", "320", at(300), 1, 1))
	again.ReplicaSets[1].Replicas = 0
	again.Deployments[0].Status.Conditions = []cluster.DeploymentCondition{progressing(reasonNewRSAvailable, at(320))}

	cases := []struct {
		name    string
		snap    *cluster.ClusterSnapshot
		q       aiops.InterruptionQuery
		until   time.Time // e 的截止时刻（零 = 上面的默认）
		verdict aiops.InterruptionVerdict
		reason  string
		updated time.Time
	}{
		{name: "完成了：截止提前到完成后 2 分钟", snap: released(at(60)), q: unreachable(broke, at(66)), verdict: aiops.InterruptionHold, updated: at(17 + 120)},
		{name: "完成满 2 分钟还断着", snap: released(at(140)), q: unreachable(broke, at(140)), verdict: aiops.InterruptionOverdue, reason: aiops.OverdueStillDown},
		{name: "发布失败", snap: failed, q: unreachable(broke, at(100)), verdict: aiops.InterruptionOverdue, reason: aiops.OverdueRolloutFailed},
		{name: "超过期限", snap: inProgress(at(580)), q: unreachable(broke, at(580)), verdict: aiops.InterruptionOverdue, reason: aiops.OverdueDeadline},
		{name: "早已恢复、还在等确认", snap: released(at(500)), q: with(unreachable(time.Time{}, at(500)), aiops.InterruptionUp), until: at(137), verdict: aiops.InterruptionClosable},
		{name: "等确认时又断了、这次没有发布", snap: released(at(400)), q: unreachable(at(380), at(400)), until: at(137), verdict: aiops.InterruptionOverdue, reason: aiops.OverdueNotCovered},
		{name: "等确认时又断了、是又一次发布", snap: again, q: unreachable(at(290), at(420)), until: at(137), verdict: aiops.InterruptionHold, updated: at(320 + 120)},
		{name: "断得太久、开始的时刻滚出了最近几次探测", snap: released(at(100)), q: unreachable(time.Time{}, at(100)), until: at(137), verdict: aiops.InterruptionHold},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e := e
			if !c.until.IsZero() {
				e.Until = c.until
			}
			r := NewRolloutJudge(&fakeSnaps{snap: c.snap}, nil).Review(context.Background(), e, c.q)
			if r.Verdict != c.verdict || r.Reason != c.reason {
				t.Fatalf("要 %s/%s，得到 %+v", c.verdict, c.reason, r)
			}
			if c.updated.IsZero() != (r.Updated == nil) || (r.Updated != nil && !r.Updated.Until.Equal(c.updated)) {
				t.Errorf("截止时刻的新值要 %v，得到 %+v", c.updated, r.Updated)
			}
		})
	}
}

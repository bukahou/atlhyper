package alertcond

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/core"
	"AtlHyper/atlhyper_master_v2/aiops/expected"
	"AtlHyper/atlhyper_master_v2/aiops/severity"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/datahub/memory"
	"AtlHyper/atlhyper_master_v2/model"
	model_v3 "AtlHyper/model_v3"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
)

// releaseWorld 一次发布从头到尾：真的引擎（真实 SQLite）、真的发布判断、自带的「从外面打不开」；快照与探测由测试给。
// 时刻都从 t0（新 ReplicaSet 建立）算
type releaseWorld struct {
	t      *testing.T
	h      *harness
	t0     time.Time
	probes *fakeProbes
	engine aiops.Engine
	seen   []aiops.IncidentTransition
	// windows 维护时段；没设就没有
	windows windowStore
}

// windowStore 维护时段的替身
type windowStore struct {
	list []*database.MaintenanceWindow
	err  error
}

func (s *windowStore) List(context.Context) ([]*database.MaintenanceWindow, error) {
	return s.list, s.err
}

func newReleaseWorld(t *testing.T) *releaseWorld {
	h := newHarness(t)
	w := &releaseWorld{t: t, h: h, t0: h.clock, probes: &fakeProbes{statuses: []model.ProbeHostStatus{up()}}}
	w.start()
	return w
}

// start 起一个引擎与告警条件服务，从库里接上没关闭的事件（主控启动）
func (w *releaseWorld) start() {
	w.t.Helper()
	e := core.NewEngine(core.EngineConfig{
		Store: memory.NewMemoryStore(time.Hour, time.Hour, time.Hour), GraphRepo: w.h.db.AIOpsGraph, BaselineRepo: w.h.db.AIOpsBaseline,
		IncidentRepo: w.h.db.AIOpsIncident, Expected: expected.Judges{expected.NewWindowJudge(&w.windows), expected.NewRolloutJudge(w.h.snaps, nil)},
	})
	if err := e.Start(context.Background()); err != nil {
		w.t.Fatal(err)
	}
	w.t.Cleanup(func() { _ = e.Stop() })
	e.SubscribeTransitions(func(tr aiops.IncidentTransition) { w.seen = append(w.seen, tr) })
	svc := NewConditionService(w.h.db.AlertConditions, e, w.h.snaps)
	svc.now = func() time.Time { return w.h.clock }
	svc.SetProbes(w.probes)
	svc.SetDetectors(&fakeGate{off: map[model.DetectorKey]bool{}}, &fakeAgents{agents: []agentmodel.AgentInfo{{ClusterID: "c1", Status: agentmodel.StatusOnline}}})
	svc.SetExpected(e)
	svc.restore()
	w.engine, w.h.svc = e, svc
}

// at 走到 t0 之后第几秒，跑一轮
func (w *releaseWorld) at(seconds int) {
	w.t.Helper()
	w.h.clock = w.t0.Add(time.Duration(seconds) * time.Second)
	if w.h.snaps.snap != nil {
		w.h.snaps.snap.FetchedAt = w.h.clock
	}
	w.h.svc.tick()
}

func (w *releaseWorld) down(since int) {
	st := down(3)
	st.FailingSince = w.t0.Add(time.Duration(since) * time.Second)
	w.probes.statuses = []model.ProbeHostStatus{st}
}

func (w *releaseWorld) up() { w.probes.statuses = []model.ProbeHostStatus{up()} }

func (w *releaseWorld) count(kind aiops.TransitionKind) int {
	n := 0
	for _, tr := range w.seen {
		if tr.Kind == kind {
			n++
		}
	}
	return n
}

// incidents 库里的全部事件，按开始先后
func (w *releaseWorld) incidents() []*aiops.Incident {
	w.t.Helper()
	list, _, err := w.engine.GetIncidents(context.Background(), aiops.IncidentQueryOpts{Limit: 20})
	if err != nil {
		w.t.Fatal(err)
	}
	for i, j := 0, len(list)-1; i < j; i, j = i+1, j-1 {
		list[i], list[j] = list[j], list[i]
	}
	return list
}

func (w *releaseWorld) only() *aiops.Incident {
	w.t.Helper()
	list := w.incidents()
	if len(list) != 1 {
		w.t.Fatalf("要有一起事件，得到 %d 起：%v", len(list), w.kinds())
	}
	return list[0]
}

func (w *releaseWorld) kinds() []aiops.TransitionKind {
	out := make([]aiops.TransitionKind, len(w.seen))
	for i, tr := range w.seen {
		out[i] = tr.Kind
	}
	return out
}

// releaseSnap shop/web 的一次发布：新 ReplicaSet 在 t0 建立；done 有值 = 那一秒全部可用
func (w *releaseWorld) releaseSnap(strategy string, done *int) *cluster.ClusterSnapshot {
	snap := routedSnap()
	snap.Routes[0].Backends = []string{"shop/web"}
	app := map[string]string{"app": "web"}
	replicas, deadline := int32(1), int32(600)
	cond := cluster.DeploymentCondition{Type: "Progressing", Status: "True", Reason: "ReplicaSetUpdated", LastUpdateTime: w.t0}
	fresh := cluster.ReplicaSet{CommonMeta: model_v3.CommonMeta{Name: "web-new", Namespace: "shop", OwnerKind: "Deployment", OwnerName: "web", CreatedAt: w.t0}, Revision: "2", Replicas: 1}
	if done != nil {
		cond.Reason, cond.LastUpdateTime = "NewReplicaSetAvailable", w.t0.Add(time.Duration(*done)*time.Second)
		fresh.AvailableReplicas = 1
	}
	snap.Services = append(snap.Services, cluster.Service{Summary: cluster.ServiceSummary{Name: "web", Namespace: "shop"}, Selector: app})
	snap.Deployments = []cluster.Deployment{{
		Summary:  cluster.DeploymentSummary{Name: "web", Namespace: "shop", Generation: 2},
		Spec:     cluster.DeploymentSpec{Replicas: &replicas, Strategy: &cluster.DeploymentStrategy{Type: strategy}, ProgressDeadlineSeconds: &deadline},
		Template: cluster.PodTemplate{Labels: app},
		Status:   cluster.DeploymentStatus{ObservedGeneration: 2, Conditions: []cluster.DeploymentCondition{cond}},
	}}
	snap.ReplicaSets = []cluster.ReplicaSet{
		{CommonMeta: model_v3.CommonMeta{Name: "web-old", Namespace: "shop", OwnerKind: "Deployment", OwnerName: "web", CreatedAt: w.t0.Add(-time.Hour)}, Revision: "1"}, fresh}
	snap.Pods = []cluster.Pod{{Summary: cluster.PodSummary{Name: "web-new-a", Namespace: "shop", OwnerKind: "ReplicaSet", OwnerName: "web-new", CreatedAt: w.t0}, Labels: app}}
	return snap
}

// beforeRelease 发布之前的样子：上一次发布早就完成了
func (w *releaseWorld) beforeRelease() *cluster.ClusterSnapshot {
	snap := w.releaseSnap("Recreate", ptr(-3600))
	snap.ReplicaSets[1].CreatedAt = w.t0.Add(-2 * time.Hour)
	return snap
}

// checkOverdue 转成正常故障：同一起、编号与开始不变、时间线记着为什么，之后不再按计划内，也只转一次
func (w *releaseWorld) checkOverdue(id string, started time.Time, reason string) {
	w.t.Helper()
	inc := w.only()
	if inc.ID != id || !inc.StartedAt.Equal(started) {
		w.t.Errorf("编号与开始不变：%s %v，要 %s %v", inc.ID, inc.StartedAt, id, started)
	}
	if inc.IsExpected() || inc.Expected == nil || inc.Expected.OverdueAt == nil {
		w.t.Errorf("库里记着转过：%+v", inc.Expected)
	}
	if n := w.count(aiops.TransitionExpectedOverdue); n != 1 {
		w.t.Errorf("只转一次，得到 %d 次：%v", n, w.kinds())
	}
	var got *aiops.ExpectedOverdueDetail
	detail, err := w.engine.GetIncidentDetail(context.Background(), id)
	if err != nil {
		w.t.Fatal(err)
	}
	for _, x := range detail.TimelineView {
		if x.Expected != nil {
			got = x.Expected
		}
	}
	if got == nil || got.Reason != reason || got.Kind != aiops.ExpectedKindRollout || got.Label != "web" {
		w.t.Errorf("时间线写着为什么转：%+v，要 %s", got, reason)
	}
	for i, tr := range w.seen {
		if tr.Kind == aiops.TransitionExpectedOverdue {
			for _, after := range w.seen[i:] {
				if after.Expected != nil {
					w.t.Errorf("转过之后的变化不再带计划内的标记：%s", after.Kind)
				}
			}
		}
	}
}

// 停旧起新的发布断 60 秒：记成计划内，每次变化都带标记；确认恢复（10 分钟都打得开）后当场关闭
func TestExpected_ReleaseOutageOpensAndCloses(t *testing.T) {
	w := newReleaseWorld(t)
	w.h.snaps.snap = w.releaseSnap("Recreate", ptr(17))
	w.down(-10)
	w.at(30)
	inc := w.only()
	if !inc.IsExpected() || inc.Expected.Kind != aiops.ExpectedKindRollout || inc.Expected.Label != "web" || !inc.Expected.Until.Equal(w.t0.Add(137*time.Second)) {
		t.Fatalf("要是计划内、截止在完成后 2 分钟：%+v", inc.Expected)
	}
	w.up()
	w.at(50)
	w.at(400) // 早过了截止时刻，还在等确认恢复：不转
	w.at(50 + model.ProbeRecoverSeconds)
	w.at(50 + model.ProbeRecoverSeconds + 30)
	inc = w.only()
	if inc.State != aiops.StateStable || inc.CloseReason != aiops.CloseReasonRecovered || !inc.IsExpected() {
		t.Errorf("确认恢复后关闭、仍是计划内：%s %q %+v", inc.State, inc.CloseReason, inc.Expected)
	}
	want := []aiops.TransitionKind{aiops.TransitionCreated, aiops.TransitionEscalated, aiops.TransitionRecoveryStarted, aiops.TransitionClosed}
	if len(w.seen) != len(want) {
		t.Fatalf("变化：%v，要 %v", w.kinds(), want)
	}
	for i, tr := range w.seen {
		if tr.Kind != want[i] || tr.Expected == nil {
			t.Errorf("第 %d 次变化 %s 要是 %s、带计划内的标记（%+v）", i, tr.Kind, want[i], tr.Expected)
		}
	}
}

// 对照：同样断一会儿，滚动更新、没有发布、手动缩到 0 的都是正常故障，恢复后照常观察 48 小时
func TestExpected_ControlsStayNormal(t *testing.T) {
	for name, snap := range map[string]func(w *releaseWorld) *cluster.ClusterSnapshot{
		"滚动更新":     func(w *releaseWorld) *cluster.ClusterSnapshot { return w.releaseSnap("RollingUpdate", ptr(17)) },
		"这段时间没有发布": (*releaseWorld).beforeRelease,
		"手动缩到 0": func(w *releaseWorld) *cluster.ClusterSnapshot {
			s := w.releaseSnap("Recreate", ptr(17))
			s.Deployments[0].Spec.Replicas = ptr(int32(0))
			return s
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newReleaseWorld(t)
			w.h.snaps.snap = snap(w)
			w.down(-10)
			w.at(30)
			if inc := w.only(); inc.Expected != nil {
				t.Fatalf("不是计划内：%+v", inc.Expected)
			}
			w.up()
			w.at(50)
			w.at(50 + model.ProbeRecoverSeconds)
			w.at(50 + model.ProbeRecoverSeconds + 30)
			if inc := w.only(); inc.State != aiops.StateRecovery {
				t.Errorf("正常故障恢复后还要观察：%s", inc.State)
			}
		})
	}
}

// 到点没恢复：完成满 2 分钟还打不开、发布失败、超过期限，各自转成正常故障，只转一次；之后再怎么发布也不变回去
func TestExpected_TurnsIntoFailure(t *testing.T) {
	for _, c := range []struct {
		name, reason string
		done         *int
		at           []int // 各轮的时刻；最后一轮转
		edit         func(*cluster.ClusterSnapshot)
	}{
		{name: "发布完成满 2 分钟还打不开", reason: aiops.OverdueStillDown, done: ptr(17), at: []int{60, 120, 140}},
		{name: "发布失败", reason: aiops.OverdueRolloutFailed, at: []int{60, 90}, edit: func(s *cluster.ClusterSnapshot) {
			s.Deployments[0].Status.Conditions[0] = cluster.DeploymentCondition{Type: "Progressing", Status: "False", Reason: "ProgressDeadlineExceeded", LastUpdateTime: s.ReplicaSets[1].CreatedAt.Add(80 * time.Second)}
		}},
		{name: "超过发布的期限还没完成", reason: aiops.OverdueDeadline, at: []int{300, 560, 580}},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newReleaseWorld(t)
			w.h.snaps.snap = w.releaseSnap("Recreate", c.done)
			w.down(-10)
			w.at(30)
			opened := w.only()
			if !opened.IsExpected() {
				t.Fatalf("先按计划内开：%+v", opened.Expected)
			}
			for i, s := range c.at {
				if i == len(c.at)-1 && c.edit != nil {
					c.edit(w.h.snaps.snap)
				}
				if i == len(c.at)-1 && w.count(aiops.TransitionExpectedOverdue) != 0 {
					t.Fatalf("还没到点不转：%v", w.kinds())
				}
				w.at(s)
			}
			w.checkOverdue(opened.ID, opened.StartedAt, c.reason)

			w.at(c.at[len(c.at)-1] + 30)
			w.h.snaps.snap = w.releaseSnap("Recreate", ptr(17))
			w.at(c.at[len(c.at)-1] + 60)
			w.checkOverdue(opened.ID, opened.StartedAt, c.reason)
		})
	}
}

// 快照还没到（主控刚重启）：先等；等到了认得出就按计划内开，60 秒还没到按正常故障开
func TestExpected_WaitsForFirstSnapshot(t *testing.T) {
	for _, c := range []struct {
		name     string
		arriveAt int // 第几秒快照到
		expected bool
	}{{"第二轮到了", 60, true}, {"一直没到", 1000, false}} {
		t.Run(c.name, func(t *testing.T) {
			w := newReleaseWorld(t)
			stale := w.beforeRelease()
			w.down(-10)
			for s := 30; s <= 90; s += 30 {
				w.h.clock = w.t0.Add(time.Duration(s) * time.Second)
				if s >= c.arriveAt {
					w.h.snaps.snap = w.releaseSnap("Recreate", ptr(17))
					w.h.snaps.snap.FetchedAt = w.h.clock
				} else {
					stale.FetchedAt = w.t0.Add(-time.Minute) // 发布之前取的那一份：路由在、发布还没影
					w.h.snaps.snap = stale
				}
				w.h.svc.tick()
				if s < 90 && s < c.arriveAt && len(w.incidents()) != 0 {
					t.Fatalf("第 %d 秒：说不准时先不开", s)
				}
			}
			inc := w.only()
			if inc.IsExpected() != c.expected {
				t.Errorf("计划内 = %v，要 %v（%+v）", inc.IsExpected(), c.expected, inc.Expected)
			}
			if !c.expected && inc.Expected != nil {
				t.Errorf("没认出来的不留计划内的记录：%+v", inc.Expected)
			}
		})
	}
}

// 主控重启：没转过的仍按计划内、恢复后照样关；到点没恢复照样转
func TestExpected_SurvivesRestart(t *testing.T) {
	t.Run("恢复了照样关", func(t *testing.T) {
		w := newReleaseWorld(t)
		w.h.snaps.snap = w.releaseSnap("Recreate", ptr(17))
		w.down(-10)
		w.at(30)
		w.start()
		w.up()
		w.at(60)
		w.at(60 + model.ProbeRecoverSeconds)
		w.at(90 + model.ProbeRecoverSeconds)
		if inc := w.only(); inc.State != aiops.StateStable || !inc.IsExpected() {
			t.Errorf("重启后仍是计划内、确认恢复后关闭：%s %+v", inc.State, inc.Expected)
		}
	})
	t.Run("到点照样转", func(t *testing.T) {
		w := newReleaseWorld(t)
		w.h.snaps.snap = w.releaseSnap("Recreate", ptr(17))
		w.down(-10)
		w.at(30)
		opened := w.only()
		w.start()
		w.at(60)
		if n := w.count(aiops.TransitionExpectedOverdue); n != 0 || !w.only().IsExpected() {
			t.Fatalf("重启后还没到点：%v", w.kinds())
		}
		w.at(140)
		w.checkOverdue(opened.ID, opened.StartedAt, aiops.OverdueStillDown)
		w.start()
		w.at(170)
		if inc := w.only(); inc.IsExpected() || w.count(aiops.TransitionExpectedOverdue) != 1 {
			t.Errorf("转过的重启后也不变回去：%+v %v", inc.Expected, w.kinds())
		}
	})
}

// 计划内期间：同一个入口又有别的检测过线 ⇒ 整起转；别的对象的错误率过线 ⇒ 自己开一起正常故障，不动计划内那起、也不归到它下面
func TestExpected_OtherSignals(t *testing.T) {
	t.Run("同一个入口的证书快到期", func(t *testing.T) {
		w := newReleaseWorld(t)
		w.h.snaps.snap = w.releaseSnap("Recreate", ptr(17))
		w.down(-10)
		w.at(30)
		opened := w.only()
		st := w.probes.statuses[0]
		st.CertKnown, st.CertDaysLeft, st.CertExpiring = true, 1, true
		w.probes.statuses[0] = st
		w.at(60)
		w.at(90)
		w.checkOverdue(opened.ID, opened.StartedAt, aiops.OverdueOtherSignal)
	})
	t.Run("别的对象错误率过线", func(t *testing.T) {
		w := newReleaseWorld(t)
		w.h.snaps.snap = w.releaseSnap("Recreate", ptr(17))
		w.h.snaps.snap.OTel = snapWith(20).OTel
		if _, err := w.h.svc.Create(context.Background(), errorRateInput(0), "alice"); err != nil {
			t.Fatal(err)
		}
		w.down(-10)
		w.at(30)
		w.at(60)
		var planned, normal int
		for _, inc := range w.incidents() {
			if inc.RootIncidentID != "" || inc.CoGroup != nil {
				t.Errorf("谁也不归到谁下面：%s %+v", inc.Subject, inc.CoGroup)
			}
			if inc.IsExpected() {
				planned++
			} else if inc.Source == database.IncidentSourceCondition && inc.Severity == severity.Critical {
				normal++
			}
		}
		if planned != 1 || normal != 1 {
			t.Errorf("计划内 %d 起、正常 %d 起，要各 1 起", planned, normal)
		}
	})
}

// 恢复观察里又断：又是一次停旧起新的发布 ⇒ 另开一起计划内的，不算复发
func TestExpected_SecondReleaseIsNotRecurrence(t *testing.T) {
	w := newReleaseWorld(t)
	w.h.snaps.snap = w.releaseSnap("RollingUpdate", ptr(17))
	w.down(-10)
	w.at(30) // 第一起是正常故障
	w.up()
	w.at(60)
	w.at(60 + model.ProbeRecoverSeconds)
	if inc := w.only(); inc.State != aiops.StateRecovery {
		t.Fatalf("先进恢复观察：%s", inc.State)
	}
	later := 60 + model.ProbeRecoverSeconds + 100
	first := w.t0
	w.t0 = first.Add(time.Duration(later) * time.Second)
	w.h.snaps.snap = w.releaseSnap("Recreate", ptr(17))
	w.down(-10)
	w.at(30)
	w.t0 = first
	list := w.incidents()
	if len(list) != 2 || list[0].IsExpected() || !list[1].IsExpected() {
		t.Fatalf("另开一起计划内的：%d 起 %v", len(list), w.kinds())
	}
	if n := w.count(aiops.TransitionRecurred); n != 0 || list[0].Recurrence != 0 {
		t.Errorf("不算复发：%v", w.kinds())
	}
}

// 复查时这一刻还断不断：过线才算还断着，零星一次失败不算；恢复观察中一律算恢复了；没有读数是不知道，不当成恢复
func TestInterruptionState(t *testing.T) {
	over := verdict{has: true, breached: []reading{{}}}
	for _, c := range []struct {
		name  string
		phase phase
		v     verdict
		want  aiops.InterruptionState
	}{
		{"过线", phaseFiring, over, aiops.InterruptionDown},
		{"有读数、没过线", phaseFiring, verdict{has: true}, aiops.InterruptionUp},
		{"过线、但还是上一次那批请求", phaseFiring, verdict{has: true, breached: over.breached, noNewEvidence: true}, aiops.InterruptionUnknown},
		{"没有读数", phaseFiring, verdict{}, aiops.InterruptionUnknown},
		{"恢复观察中没有读数", phaseRecovering, verdict{}, aiops.InterruptionUp},
	} {
		if got := (&condState{phase: c.phase}).interruptionState(c.v); got != c.want {
			t.Errorf("%s：%v，要 %v", c.name, got, c.want)
		}
	}
}

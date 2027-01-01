package alertcond

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
)

// windowSeconds 测试里的维护时段：t0 起 20 分钟，全部对象
const windowSeconds = 1200

func newWindowWorld(t *testing.T) *releaseWorld {
	w := newReleaseWorld(t)
	start, end := w.t0, w.t0.Add(windowSeconds*time.Second)
	w.windows.list = []*database.MaintenanceWindow{{ID: 1, Name: "换交换机", Kind: database.MaintenanceOnce, StartsAt: &start, EndsAt: &end, Enabled: true}}
	w.h.snaps.snap = w.beforeRelease()
	return w
}

// quiet 一份各项读数都正常的快照；loud 各种指标都过线
func quiet(w *releaseWorld) *cluster.ClusterSnapshot { return withReadings(w, 1, 10) }
func loud(w *releaseWorld) *cluster.ClusterSnapshot  { return withReadings(w, 20, 95) }

func withReadings(w *releaseWorld, errorRate, pct float64) *cluster.ClusterSnapshot {
	snap := w.beforeRelease()
	snap.OTel = snapWith(errorRate).OTel
	snap.OTel.MetricsNodes[1].CPU.UsagePct = pct
	snap.OTel.VolumesNow = pvcSnap().OTel.VolumesNow[1:2]
	snap.OTel.VolumesNow[0].UsedBytes = int64(pct)
	overLimit(snap, pct)
	return snap
}

// overLimit shop/web 的 Pod 内存用到上限的百分之几
func overLimit(snap *cluster.ClusterSnapshot, pct float64) {
	snap.Pods[0].Status.MemoryUsage = strconv.Itoa(int(pct)) + "Mi"
	snap.Pods[0].Containers = []cluster.PodContainerDetail{{Name: "app", Limits: map[string]string{"memory": "100Mi"}}}
}

// windowConditions 各种指标的条件：错误率、节点 CPU、Pod 内存（主体是 shop/web 这个工作负载）、存储卷、错误次数
func windowConditions(t *testing.T, w *releaseWorld, errs *fakeErrors) {
	t.Helper()
	w.h.svc.SetErrors(errs)
	node := errorRateInput(0)
	node.Name, node.Metric, node.Target, node.Threshold = "节点 CPU", "node.cpu", model.ConditionTarget{Kind: model.ConditionTargetNode, Name: "n2"}, ptr(80.0)
	pod := errorRateInput(0)
	pod.Name, pod.Metric, pod.Target, pod.Threshold = "Pod 内存", "pod.memory_limit_pct", model.ConditionTarget{Kind: model.ConditionTargetPod, Namespace: "shop"}, ptr(80.0)
	for _, in := range []model.ConditionInput{errorRateInput(0), node, pod, pvcInput("cache", 80), errorInput("error_group.count_5m", 3)} {
		if _, err := w.h.svc.Create(context.Background(), in, "alice"); err != nil {
			t.Fatalf("%s：%v", in.Name, err)
		}
	}
}

func errorsNow(n int64) *fakeErrors {
	return &fakeErrors{ready: true, recent: map[time.Duration]model.ErrorRecentCount{5 * time.Minute: {Service: "inventory", Namespace: "shop", Count: n}}}
}

// 用户定的条件不管看哪个指标，时段里过线都记成计划内；结束时回到线内的关闭（不等 48 小时），还过线的转成正常故障
func TestWindow_ConditionsOfAnyMetric(t *testing.T) {
	for _, c := range []struct {
		name      string
		recovered bool
	}{{"结束前回到线内", true}, {"结束时还过线", false}} {
		t.Run(c.name, func(t *testing.T) {
			w := newWindowWorld(t)
			errs := errorsNow(9)
			windowConditions(t, w, errs)
			w.h.snaps.snap = loud(w)
			w.at(30)
			opened := w.incidents()
			if len(opened) != 5 {
				t.Fatalf("五条条件各开一起，得到 %d 起：%v", len(opened), w.kinds())
			}
			for _, inc := range opened {
				if !inc.IsExpected() || inc.Expected.Kind != aiops.ExpectedKindWindow || inc.Expected.Label != "换交换机" || !inc.Expected.Until.Equal(w.t0.Add(windowSeconds*time.Second)) {
					t.Errorf("%s 要是计划内、截止在时段结束：%+v", inc.Subject, inc.Expected)
				}
			}
			if c.recovered {
				w.h.snaps.snap = quiet(w)
				errs.recent = errorsNow(0).recent
			}
			w.at(60)
			w.at(60 + int(clearHold/time.Second))
			w.at(windowSeconds - 1)
			if n := w.count(aiops.TransitionClosed) + w.count(aiops.TransitionExpectedOverdue); n != 0 {
				t.Errorf("时段没结束：不关也不转，得到 %v", w.kinds())
			}
			w.at(windowSeconds)
			w.at(windowSeconds + 30)
			for _, inc := range w.incidents() {
				switch {
				case c.recovered && (inc.State != aiops.StateStable || !inc.IsExpected()):
					t.Errorf("%s 时段一结束就关、仍是计划内：%s %+v", inc.Subject, inc.State, inc.Expected)
				case !c.recovered && (inc.State != aiops.StateIncident || inc.IsExpected() || inc.Expected.OverdueAt == nil):
					t.Errorf("%s 转成正常故障：%s %+v", inc.Subject, inc.State, inc.Expected)
				}
			}
			want := map[bool]int{true: 0, false: 5}[c.recovered]
			if n := w.count(aiops.TransitionExpectedOverdue); n != want {
				t.Errorf("转了 %d 次，要 %d 次", n, want)
			}
			for _, tr := range w.seen {
				if tr.Kind == aiops.TransitionExpectedOverdue && tr.Overdue.Reason != aiops.OverdueWindowEnded {
					t.Errorf("为什么转：%s", tr.Overdue.Reason)
				}
			}
		})
	}
}

// 「证书快到期」时段里开的：几个小时修不好，结束时还过线就转成正常故障
func TestWindow_CertExpiring(t *testing.T) {
	w := newWindowWorld(t)
	st := up()
	st.CertKnown, st.CertDaysLeft, st.CertExpiring = true, 1, true
	w.probes.statuses = []model.ProbeHostStatus{st}
	w.at(30)
	if inc := w.only(); !inc.IsExpected() {
		t.Fatalf("时段里新开的按计划内：%+v", inc.Expected)
	}
	w.at(windowSeconds)
	if inc := w.only(); inc.IsExpected() || inc.Expected.OverdueAt == nil {
		t.Errorf("结束时还过线：转成正常故障 %+v", inc.Expected)
	}
}

// 时段开始前就出了问题的不算，即使事件是时段里才开的：持续时长还没满的条件、失败次数还没到线的探测都一样
func TestWindow_BrokeBefore(t *testing.T) {
	t.Run("条件开始前就过线", func(t *testing.T) {
		w := newWindowWorld(t)
		if _, err := w.h.svc.Create(context.Background(), errorRateInput(300), "alice"); err != nil {
			t.Fatal(err)
		}
		w.h.snaps.snap = loud(w)
		w.at(-60)
		w.at(240)
		if inc := w.only(); inc.Expected != nil {
			t.Errorf("开始前就过线的是正常故障：%+v", inc.Expected)
		}
	})
	t.Run("探测开始前就失败", func(t *testing.T) {
		w := newWindowWorld(t)
		w.down(-10)
		w.at(30)
		if inc := w.only(); inc.Expected != nil {
			t.Errorf("开始前就打不开的是正常故障：%+v", inc.Expected)
		}
	})
}

// 时段前就进行中的正常故障：时段里又并进别的条件、一直到结束都不变，不转、不带计划内的标记
func TestWindow_OngoingIncidentUnchanged(t *testing.T) {
	w := newWindowWorld(t)
	w.down(-300)
	w.at(-60)
	opened := w.only()
	st := w.probes.statuses[0]
	st.CertKnown, st.CertDaysLeft, st.CertExpiring = true, 1, true
	w.probes.statuses[0] = st
	for _, s := range []int{30, 60, windowSeconds, windowSeconds + 60} {
		w.at(s)
	}
	inc := w.only()
	if inc.ID != opened.ID || inc.Expected != nil || inc.State != aiops.StateIncident {
		t.Errorf("时段前就有的不受影响：%+v", inc)
	}
	if w.count(aiops.TransitionConditionMatched) != 1 {
		t.Errorf("别的检测照常并进去：%v", w.kinds())
	}
	for _, tr := range w.seen {
		if tr.Expected != nil {
			t.Errorf("每次变化都不带计划内的标记（照常通知）：%s", tr.Kind)
		}
	}
}

// 正常故障还在恢复观察（最长 48 小时）里，时段内同一个对象又出问题：另开一起计划内的，不重新打开旧的、不算复发。
// 自带检测与用户定的条件都一样
func TestWindow_BreaksAgainDuringObservation(t *testing.T) {
	breaking := map[string]func(w *releaseWorld, since int){
		"自带检测":   func(w *releaseWorld, since int) { w.down(since) },
		"用户定的条件": func(w *releaseWorld, _ int) { w.h.snaps.snap = loud(w) },
	}
	for name, down := range breaking {
		for _, ago := range []int{1000, 36 * 3600} { // 恢复不久、恢复已经很久
			t.Run(name, func(t *testing.T) {
				w := newWindowWorld(t)
				if name == "用户定的条件" {
					if _, err := w.h.svc.Create(context.Background(), errorRateInput(0), "alice"); err != nil {
						t.Fatal(err)
					}
				}
				start := -ago - 1000
				down(w, start)
				w.at(start + 30)
				w.up()
				w.h.snaps.snap = quiet(w)
				w.at(start + 60)
				w.at(start + 60 + model.ProbeRecoverSeconds)
				if inc := w.only(); inc.State != aiops.StateRecovery || inc.Expected != nil {
					t.Fatalf("先有一起正常故障在恢复观察：%s %+v", inc.State, inc.Expected)
				}
				down(w, 20)
				w.at(40)
				w.up()
				w.h.snaps.snap = quiet(w)
				w.at(70)
				w.at(70 + model.ProbeRecoverSeconds)
				w.at(windowSeconds)
				w.at(windowSeconds + 30)
				list := w.incidents()
				if len(list) != 2 || list[0].IsExpected() || !list[1].IsExpected() || list[0].Recurrence != 0 || w.count(aiops.TransitionRecurred) != 0 {
					t.Fatalf("另开一起计划内的：%d 起 %v", len(list), w.kinds())
				}
				if list[1].State != aiops.StateStable {
					t.Errorf("时段一结束就关：%s", list[1].State)
				}
			})
		}
	}
}

// 时段里又并进别的检测：照旧算计划内（时段盖住所有信号）；改、停用、删掉时段只影响之后
func TestWindow_HoldsUntilItsOwnEnd(t *testing.T) {
	w := newWindowWorld(t)
	w.down(10)
	w.at(30)
	st := w.probes.statuses[0]
	st.CertKnown, st.CertDaysLeft, st.CertExpiring = true, 1, true
	w.probes.statuses[0] = st
	w.at(60)
	w.at(90)
	if inc := w.only(); !inc.IsExpected() || w.count(aiops.TransitionConditionMatched) != 1 {
		t.Fatalf("并进别的检测照旧算计划内：%+v %v", inc.Expected, w.kinds())
	}
	w.windows.list = nil // 删掉时段：已经记下的仍按自己存的截止时刻
	w.at(600)
	if inc := w.only(); !inc.IsExpected() {
		t.Errorf("删掉时段不影响已经记下的：%+v", inc.Expected)
	}
	w.at(windowSeconds)
	if inc := w.only(); inc.IsExpected() || inc.Expected.OverdueAt == nil {
		t.Errorf("到自己存的截止时刻还断着：转成正常故障 %+v", inc.Expected)
	}
}

// 主控在时段里重启：接着按计划内，到结束照样转，只转一次
func TestWindow_SurvivesRestart(t *testing.T) {
	w := newWindowWorld(t)
	w.down(10)
	w.at(30)
	w.start()
	w.at(60)
	w.at(windowSeconds)
	w.at(windowSeconds + 30)
	if inc := w.only(); inc.IsExpected() || inc.Expected.OverdueAt == nil || w.count(aiops.TransitionExpectedOverdue) != 1 {
		t.Errorf("重启后到点照样转一次：%+v %v", inc.Expected, w.kinds())
	}
}

// 读不到维护时段：当正常故障开；不挡发布那一种的判断
func TestWindow_ReadFailureIsNormal(t *testing.T) {
	w := newWindowWorld(t)
	w.windows.err = errors.New("读库失败")
	w.down(10)
	w.at(30)
	if inc := w.only(); inc.Expected != nil || inc.Severity != severity.Critical {
		t.Errorf("读不到时段按正常故障：%+v", inc.Expected)
	}
}

// 问的面放宽之后，发布期间出的别的信号照旧是正常故障（主体就是正在发布的那个工作负载时一样）；
// Pod 这一类还是上一轮的、发布判断说不准时，也不因此晚开
func TestExpected_ReleaseDoesNotCoverOtherSignals(t *testing.T) {
	for _, stale := range []bool{false, true} {
		w := newReleaseWorld(t)
		snap := w.releaseSnap("Recreate", nil)
		snap.OTel = loud(w).OTel
		overLimit(snap, 95)
		if stale {
			snap.StaleKinds = []cluster.StaleKind{{Kind: cluster.StaleKindPods, LastSuccessAt: w.t0.Add(-time.Minute)}}
		}
		w.h.snaps.snap = snap
		windowConditions(t, w, errorsNow(9))
		w.at(30)
		list := w.incidents()
		if len(list) != 5 {
			t.Fatalf("Pod 沿用上一轮 = %v：第一轮就开，得到 %d 起：%v", stale, len(list), w.kinds())
		}
		subjects := map[string]bool{}
		for _, inc := range list {
			subjects[inc.Subject] = true
			if inc.Expected != nil {
				t.Errorf("%s 是正常故障：%+v", inc.Subject, inc.Expected)
			}
		}
		if !subjects["shop/deployment/web"] {
			t.Errorf("要有一起的主体就是正在发布的工作负载：%v", subjects)
		}
	}
}

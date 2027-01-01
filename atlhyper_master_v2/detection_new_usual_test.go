package atlhyper_master_v2

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
)

// 「就当新的平时」走完整条路（真的库与各服务）：认下之后停在那里不再报，再差很多照报，自己好了之后再变差照原来的报，主控重启仍认得，能撤回

// stage 从出事起过了多久、变成平时的几倍
type stage struct {
	after time.Duration
	times float64
}

// stages 出事之后一段段的变化
func stages(broke time.Time, list ...stage) change {
	return func(now time.Time) float64 {
		out := 1.0
		for _, s := range list {
			if !now.Before(broke.Add(s.after)) {
				out = s.times
			}
		}
		return out
	}
}

// openOne 现在开着的那一起（要正好一起），连同「就当新的平时」一栏
func (p *detectionPlay) openOne(t *testing.T, subject string) *aiops.IncidentDetail {
	t.Helper()
	open, err := p.engine.OpenIncidents(context.Background())
	if err != nil {
		t.Error(err)
		return nil
	}
	open = slices.DeleteFunc(open, func(i *aiops.Incident) bool {
		return i.State != aiops.StateWarning && i.State != aiops.StateIncident || i.Subject != subject
	})
	if len(open) != 1 {
		t.Errorf("%s 开着 %d 起，应为 1", subject, len(open))
		for _, i := range must(p.engine.GetIncidents(context.Background(), aiops.IncidentQueryOpts{ClusterID: "east", Limit: 20})) {
			t.Logf("%s %s %v 起 %v 止", i.Subject, i.State, i.StartedAt, i.ResolvedAt)
		}
		return nil
	}
	d, err := p.engine.GetIncidentDetail(context.Background(), open[0].ID)
	if err != nil || d == nil {
		t.Errorf("读事件：%v", err)
	}
	return d
}

func must(list []*aiops.Incident, _ int, _ error) []*aiops.Incident { return list }

// accept 认下一起里变差的全部几项，返回事件号与认下的几项
func (p *detectionPlay) accept(t *testing.T, subject string) (string, []aiops.NewUsualItem) {
	t.Helper()
	d := p.openOne(t, subject)
	if d == nil {
		return "", nil
	}
	if d.NewUsual == nil || d.NewUsual.Status != aiops.NewUsualStatusAvailable {
		t.Errorf("满了一天应能认：%+v", d.NewUsual)
		return d.ID, nil
	}
	seen := []aiops.NewUsualKey{}
	for _, i := range d.NewUsual.Items {
		seen = append(seen, i.Key())
	}
	if err := p.engine.AcceptNewUsual(context.Background(), d.ID, "alice", seen); err != nil {
		t.Errorf("认作新的平时：%v", err)
	}
	p.settle()
	return d.ID, d.NewUsual.Items
}

const checkoutService = "shop/service/checkout@prod"

// ofSubject 出事之后在这个对象上开的
func (out detectionOutcome) ofSubject(subject string) (list []*openedIncident) {
	for _, inc := range out.incidents {
		if inc.subject == subject {
			list = append(list, inc)
		}
	}
	return list
}

// toldAfter 这个时刻之后说到它的通知
func (out detectionOutcome) toldAfter(at time.Time, subject string) (list []flowLine) {
	name := strings.TrimSuffix(aiops.DescribeEntity(subject), "@prod")
	for _, l := range out.told {
		if text, ok := l.detail.(string); l.at.After(at) && (!ok || strings.Contains(text, name) || strings.Contains(text, "checkout")) {
			list = append(list, l)
		}
	}
	return list
}

func TestNewUsual_StaysQuietThenWorseIsTold(t *testing.T) {
	if withoutRace.Rerun(t, "TestNewUsual_StaysQuietThenWorseIsTold") {
		return
	}
	t.Parallel()
	const agreed, worse = 25 * time.Hour, 50 * time.Hour
	for _, c := range []struct {
		name   string
		set    func(a *sceneApp, broke time.Time)
		metric string
	}{
		{"延迟", func(a *sceneApp, broke time.Time) { a.slower = stages(broke, stage{0, 2}, stage{worse, 4}) }, aiops.MetricSustainedLatency},
		{"错误率", func(a *sceneApp, broke time.Time) {
			times := stages(broke, stage{0, 8}, stage{worse, 16})
			a.fails = func(now time.Time) float64 {
				if v := times(now); v > 1 {
					return v / 100
				}
				return a.failing
			}
		}, aiops.MetricSustainedErrorRate},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			var first string
			var items []aiops.NewUsualItem
			var at time.Time
			out := playDetection(t, detectionScenario{name: "新的平时：再差一倍，" + c.name, group: groupFault, usual: shortUsual, play: func(p *detectionPlay) {
				c.set(p.w.app("checkout"), p.broke)
				p.steady(time.Hour)
				if d := p.openOne(t, checkoutService); d != nil {
					if d.NewUsual == nil || d.NewUsual.Status != aiops.NewUsualStatusWaiting || d.NewUsual.AvailableAt == nil || d.NewUsual.AvailableAt.Sub(d.NewUsual.Items[0].Usual.Since) != 24*time.Hour {
						t.Errorf("没满一天：%+v", d.NewUsual)
					}
					if err := p.engine.AcceptNewUsual(context.Background(), d.ID, "alice", nil); !errors.Is(err, aiops.ErrNewUsualNotYet) {
						t.Errorf("没满一天不能认：%v", err)
					}
				}
				p.coarse(agreed - time.Hour)
				if d := p.openOne(t, checkoutService); d != nil {
					if err := p.engine.AcceptNewUsual(context.Background(), d.ID, "alice", nil); !errors.Is(err, aiops.ErrNewUsualChanged) {
						t.Errorf("没看到的几项不能替他认：%v", err)
					}
				}
				first, items = p.accept(t, checkoutService)
				at = time.Now()
				if d, err := p.engine.GetIncidentDetail(context.Background(), first); err != nil || d.State != aiops.StateStable || d.CloseReason != aiops.CloseReasonNewUsual ||
					d.Recovery().Recovered || d.NewUsual == nil || d.NewUsual.Status != aiops.NewUsualStatusAccepted || d.NewUsual.AcceptedBy != "alice" {
					t.Errorf("认下之后：%+v %v", d, err)
				}
				p.coarse(worse - agreed)
				p.steady(time.Hour)
			}})
			if !slices.ContainsFunc(items, func(i aiops.NewUsualItem) bool { return i.Metric == c.metric && i.Usual.Now != nil }) {
				t.Fatalf("认下的几项：%+v", items)
			}
			list := out.ofSubject(checkoutService)
			if len(list) != 2 || list[0].id != first || len(list[0].recovered) != 0 {
				t.Fatalf("应开两起（认下的、又差一倍的），开了 %d 起", len(list))
			}
			if late := list[1].at.Sub(out.broke.Add(worse)); late < 0 || late > 45*time.Minute {
				t.Errorf("又差一倍之后 %v 才开", late)
			}
			told := out.toldAfter(at.Add(-time.Second), checkoutService)
			for _, l := range told {
				t.Logf("%s %v", spanText(l.at.Sub(out.broke)), l.detail)
			}
			if len(told) != 2 { // 就此收掉的一条、又差一倍的一条
				t.Errorf("认下之后通知 %d 条，应为 2", len(told))
			}
		})
	}
}

// 认下之后自己回到原来的水平，几小时后又变差：照原来的平时报
func TestNewUsual_BackToNormalThenWorseIsTold(t *testing.T) {
	if withoutRace.Rerun(t, "TestNewUsual_BackToNormalThenWorseIsTold") {
		return
	}
	t.Parallel()
	const agreed, better, again = 25 * time.Hour, 30 * time.Hour, 36 * time.Hour
	for _, restart := range []bool{false, true} {
		t.Run(map[bool]string{false: "主控没停过", true: "回来之后主控重启"}[restart], func(t *testing.T) {
			t.Parallel()
			var first string
			out := playDetection(t, detectionScenario{name: "新的平时：好了又变差", group: groupFault, usual: shortUsual, play: func(p *detectionPlay) {
				p.w.app("checkout").slower = stages(p.broke, stage{0, 2}, stage{better, 1}, stage{again, 2})
				p.coarse(agreed)
				first, _ = p.accept(t, checkoutService)
				p.coarse(better - agreed + 2*time.Hour)
				if restart {
					p.masterDown(time.Minute)
				}
				if d, err := p.engine.GetIncidentDetail(context.Background(), first); err != nil || d == nil || d.NewUsual == nil || d.NewUsual.Status != aiops.NewUsualStatusEnded || d.NewUsual.Items[0].EndReason != aiops.NewUsualReturned {
					t.Errorf("回到原来之后应作废：%+v %v", d.NewUsual, err)
				}
				p.coarse(again - better - 2*time.Hour)
				p.steady(time.Hour)
			}})
			list := out.ofSubject(checkoutService)
			if len(list) != 2 {
				t.Fatalf("应开两起，开了 %d 起", len(list))
			}
			if late := list[1].at.Sub(out.broke.Add(again)); late < 0 || late > 20*time.Minute {
				t.Errorf("又变差之后 %v 才开", late)
			}
		})
	}
}

// 认下之后主控重启：仍认得，停在那里不报；再差一倍照报。撤回之后照原来的平时另开一起
func TestNewUsual_MasterRestartAndUndo(t *testing.T) {
	if withoutRace.Rerun(t, "TestNewUsual_MasterRestartAndUndo") {
		return
	}
	t.Parallel()
	const agreed, undone, worse = 25 * time.Hour, 32 * time.Hour, 31 * time.Hour
	for _, undo := range []bool{false, true} {
		t.Run(map[bool]string{false: "再差一倍", true: "撤回"}[undo], func(t *testing.T) {
			t.Parallel()
			var first string
			out := playDetection(t, detectionScenario{name: "新的平时：主控重启", group: groupFault, usual: shortUsual, play: func(p *detectionPlay) {
				change := []stage{{0, 2}}
				if !undo {
					change = append(change, stage{worse, 4})
				}
				p.w.app("checkout").slower = stages(p.broke, change...)
				p.coarse(agreed)
				first, _ = p.accept(t, checkoutService)
				p.coarse(time.Hour)
				p.masterDown(time.Minute)
				p.coarse(worse - agreed - time.Hour)
				if !undo {
					p.steady(time.Hour)
					return
				}
				p.coarse(undone - worse)
				if err := p.engine.UndoNewUsual(context.Background(), first, "bob"); err != nil {
					t.Errorf("撤回：%v", err)
				}
				p.steady(10 * time.Minute)
				d, err := p.engine.GetIncidentDetail(context.Background(), first)
				if err != nil || d.NewUsual.Status != aiops.NewUsualStatusEnded || d.NewUsual.UndoneBy != "bob" || d.NewUsual.Items[0].EndReason != aiops.NewUsualUndone {
					t.Errorf("撤回之后：%+v %v", d.NewUsual, err)
				}
				if err := p.engine.UndoNewUsual(context.Background(), first, "bob"); !errors.Is(err, aiops.ErrNewUsualNotInForce) {
					t.Errorf("撤回过了：%v", err)
				}
			}})
			list, from, within := out.ofSubject(checkoutService), worse, 20*time.Minute
			if undo {
				from, within = undone, 5*time.Minute
			}
			if len(list) != 2 {
				t.Fatalf("应开两起，开了 %d 起", len(list))
			}
			if late := list[1].at.Sub(out.broke.Add(from)); late < 0 || late > within {
				t.Errorf("%v 才开", late)
			}
		})
	}
}

// 一个请求都没有的认下之后不再报；有请求了就算回来了，之后又没有了照报
func TestNewUsual_NoRequests(t *testing.T) {
	if withoutRace.Rerun(t, "TestNewUsual_NoRequests") {
		return
	}
	t.Parallel()
	const agreed, back, again = 25 * time.Hour, 34 * time.Hour, 38 * time.Hour
	const orders = "shop/service/orders@prod"
	var first string
	out := playDetection(t, detectionScenario{name: "新的平时：没有请求", group: groupFault, usual: shortUsual, play: func(p *detectionPlay) {
		p.w.app("checkout").calls = nil
		p.w.app("orders").rate = stages(p.broke, stage{0, 0}, stage{back, 1}, stage{again, 0})
		p.coarse(agreed)
		first, _ = p.accept(t, orders)
		p.coarse(back - agreed + time.Hour)
		if d, err := p.engine.GetIncidentDetail(context.Background(), first); err != nil || d == nil || d.NewUsual == nil || d.NewUsual.Status != aiops.NewUsualStatusEnded {
			t.Errorf("有请求了就算回来了：%+v %v", d, err)
		}
		p.coarse(again - back - time.Hour)
		p.steady(time.Hour)
	}})
	list := out.ofSubject(orders)
	if len(list) != 2 {
		t.Fatalf("应开两起，开了 %d 起", len(list))
	}
	if late := list[1].at.Sub(out.broke.Add(again)); late < 0 || late > 15*time.Minute {
		t.Errorf("又没有请求之后 %v 才开", late)
	}
}

// 被调用的那个慢了，带慢调用它的：认下最底下那个之后，调用它的也不另开
func TestNewUsual_CallersStayQuiet(t *testing.T) {
	if withoutRace.Rerun(t, "TestNewUsual_CallersStayQuiet") {
		return
	}
	t.Parallel()
	const orders = "shop/service/orders@prod"
	out := playDetection(t, detectionScenario{name: "新的平时：带慢上游的", group: groupFault, usual: shortUsual, play: func(p *detectionPlay) {
		p.w.app("orders").slower = steps(p.broke, 1, 5)
		p.w.app("checkout").slower = steps(p.broke, 1, 3)
		p.coarse(25 * time.Hour)
		p.accept(t, orders)
		p.coarse(20 * time.Hour)
	}})
	for _, inc := range out.incidents {
		if strings.Contains(inc.subject, "/service/") && inc.subject != orders {
			t.Errorf("%s 出事之后 %s 另开了一起", inc.subject, spanText(inc.at.Sub(out.broke)))
		}
	}
	if len(out.ofSubject(orders)) != 1 {
		t.Errorf("最底下那个开了 %d 起，应为 1", len(out.ofSubject(orders)))
	}
}

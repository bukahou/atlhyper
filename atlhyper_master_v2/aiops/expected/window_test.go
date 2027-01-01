package expected

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

type windowList struct {
	list []*database.MaintenanceWindow
	err  error
}

func (w windowList) List(context.Context) ([]*database.MaintenanceWindow, error) {
	return w.list, w.err
}

var tokyo = time.FixedZone("JST", 9*3600)

// monday 2026-01-05（周一）当地的几点几分
func monday(hour, minute int) time.Time { return time.Date(2026, 1, 5, hour, minute, 0, 0, tokyo) }

// mondayReboot 每周一 07:00 起 20 分钟，全部对象
var mondayReboot = &database.MaintenanceWindow{ID: 7, Name: "每周重启路由器", Kind: database.MaintenanceWeekly, Weekdays: []time.Weekday{time.Monday},
	StartTime: "07:00", DurationMinutes: 20, TimeZone: "Asia/Tokyo", Enabled: true}

// errorsRising 服务的错误率从 broke 起过线、到 now 还在
func errorsRising(broke, now time.Time) aiops.InterruptionQuery {
	return aiops.InterruptionQuery{ClusterID: "c1", Subject: "shop/service/checkout@prod", Signal: aiops.SignalAnyOther, BrokeAt: broke, State: aiops.InterruptionDown, Now: now}
}

func TestWindowJudge_Expect(t *testing.T) {
	ctx := context.Background()
	scoped := *mondayReboot
	scoped.ID, scoped.Name, scoped.DurationMinutes, scoped.Namespace, scoped.Subject = 3, "只管 checkout", 30, "shop", "shop/service/checkout"
	j := NewWindowJudge(windowList{list: []*database.MaintenanceWindow{mondayReboot, &scoped}})

	got, err := j.Expect(ctx, errorsRising(monday(7, 2), monday(7, 3)))
	if err != nil || got == nil || got.Kind != aiops.ExpectedKindWindow || got.Ref != "3" || got.Label != "只管 checkout" || !got.Until.Equal(monday(7, 30)) {
		t.Errorf("两条都盖住取结束晚的，编号、名字、这一次的结束时刻都给：%+v, %v", got, err)
	}
	for _, s := range []aiops.InterruptionSignal{aiops.SignalUnreachable, aiops.SignalUnavailable, aiops.SignalAnyOther} {
		q := errorsRising(monday(7, 2), monday(7, 3))
		q.Signal, q.Subject = s, "pay/deployment/web"
		if got, err := j.Expect(ctx, q); err != nil || got == nil || got.Ref != "7" {
			t.Errorf("不管哪类信号都认：%s 得到 %+v, %v", s, got, err)
		}
	}
	q := errorsRising(time.Time{}, monday(7, 3))
	if got, _ := j.Expect(ctx, q); got == nil {
		t.Error("不知道什么时候出的问题：用现在")
	}
	q.Now = monday(7, 40)
	if got, _ := j.Expect(ctx, q); got != nil {
		t.Errorf("不知道什么时候出的问题、现在不在时段里：不算，得到 %+v", got)
	}
}

func TestWindowJudge_Review(t *testing.T) {
	// 时段读不出来也不影响复查：只看记下的截止时刻
	j := NewWindowJudge(windowList{err: errRead})
	e := aiops.ExpectedInterruption{Kind: aiops.ExpectedKindWindow, Ref: "7", Label: "每周重启路由器", Until: monday(7, 20)}
	for _, c := range []struct {
		name       string
		state      aiops.InterruptionState
		broke, now time.Time
		other      bool
		want       aiops.InterruptionVerdict
		reason     string
	}{
		{name: "时段里已恢复：到结束才能关", state: aiops.InterruptionUp, broke: monday(7, 2), now: monday(7, 19), want: aiops.InterruptionHold},
		{name: "时段里又出了别的问题：照旧", state: aiops.InterruptionDown, broke: monday(7, 2), now: monday(7, 10), other: true, want: aiops.InterruptionHold},
		{name: "结束那一刻还断着", state: aiops.InterruptionDown, broke: monday(7, 2), now: monday(7, 20), want: aiops.InterruptionOverdue, reason: aiops.OverdueWindowEnded},
		{name: "结束时断着、又出过别的问题：原因仍是时段结束", state: aiops.InterruptionDown, broke: monday(7, 2), now: monday(7, 20), other: true, want: aiops.InterruptionOverdue, reason: aiops.OverdueWindowEnded},
		{name: "结束那一刻已恢复（或正在确认）", state: aiops.InterruptionUp, broke: monday(7, 2), now: monday(7, 20), want: aiops.InterruptionClosable},
		{name: "时段里恢复、结束后又断", state: aiops.InterruptionDown, broke: monday(7, 21), now: monday(7, 22), want: aiops.InterruptionOverdue, reason: aiops.OverdueNotCovered},
		{name: "结束后一直没有读数", state: aiops.InterruptionUnknown, broke: monday(7, 2), now: monday(7, 36), want: aiops.InterruptionOverdue, reason: aiops.OverdueCannotTell},
	} {
		q := errorsRising(c.broke, c.now)
		q.State, q.OtherSignal = c.state, c.other
		if got := j.Review(context.Background(), e, q); got.Verdict != c.want || got.Reason != c.reason {
			t.Errorf("%s：得到 %+v，要 %s %s", c.name, got, c.want, c.reason)
		}
	}
}

// 问的面放宽之后，发布那一种的口径不变：错误率、延迟、依赖传来的风险这些一律不认，也不说「再等等」、不去读快照；
// 又出了别的问题马上转
func TestRolloutJudge_RefusesOtherSignals(t *testing.T) {
	ctx := context.Background()
	for name, snaps := range map[string]*fakeSnaps{"正在发布": {snap: released(at(60))}, "快照没到": {}, "快照读不出来": {err: errRead}} {
		j := NewRolloutJudge(snaps, nil)
		q := unreachable(at(-5), at(66))
		q.Signal = aiops.SignalAnyOther
		if got, err := j.Expect(ctx, q); got != nil || err != nil {
			t.Errorf("%s：别的信号不认，得到 %+v, %v", name, got, err)
		}
		q.Signal, q.Subject = aiops.SignalAnyOther, "shop/deployment/checkout"
		if got, err := j.Expect(ctx, q); got != nil || err != nil {
			t.Errorf("%s：主体就是正在发布的工作负载也不认，得到 %+v, %v", name, got, err)
		}
	}
	j := NewRolloutJudge(&fakeSnaps{snap: released(at(60))}, nil)
	e, _ := j.Expect(ctx, unreachable(at(-5), at(66)))
	if e == nil {
		t.Fatal("对照：打不开的认得出")
	}
	for _, state := range []aiops.InterruptionState{aiops.InterruptionDown, aiops.InterruptionUp, aiops.InterruptionUnknown} {
		q := with(unreachable(at(-5), at(70)), state)
		q.OtherSignal = true
		if r := j.Review(ctx, *e, q); r.Verdict != aiops.InterruptionOverdue || r.Reason != aiops.OverdueOtherSignal {
			t.Errorf("又出了别的问题（%s）：马上转，得到 %+v", state, r)
		}
	}
}

// 时段与发布都盖得住时按时段算（范围更大、别的信号也盖）；时段读不出来时发布照样认
func TestJudges_WindowFirst(t *testing.T) {
	window := &database.MaintenanceWindow{ID: 1, Name: "换交换机", Kind: database.MaintenanceOnce, StartsAt: ptrTo(at(-60)), EndsAt: ptrTo(at(3600)), Enabled: true}
	rollout := NewRolloutJudge(&fakeSnaps{snap: released(at(60))}, nil)
	for name, c := range map[string]struct {
		windows windowList
		want    string
	}{"都盖得住": {windowList{list: []*database.MaintenanceWindow{window}}, aiops.ExpectedKindWindow}, "时段读不出来": {windowList{err: errRead}, aiops.ExpectedKindRollout}} {
		got, err := (Judges{NewWindowJudge(c.windows), rollout}).Expect(context.Background(), unreachable(at(-5), at(66)))
		if err != nil || got == nil || got.Kind != c.want {
			t.Errorf("%s：得到 %+v, %v，要 %s", name, got, err, c.want)
		}
	}
}

func ptrTo[T any](v T) *T { return &v }

package alertcond

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// failing 最近一次没打开、还没到门槛（时好时坏时常见的样子）
func failing(at time.Time) model.ProbeHostStatus {
	return model.ProbeHostStatus{Host: shopHost, Known: true, ConsecutiveFailures: 1, FailAfter: 3, LastFailureAt: at}
}

// upAfter 最近一次打得开，最近几次里有一次在 at 失败过
func upAfter(at time.Time) model.ProbeHostStatus {
	return model.ProbeHostStatus{Host: shopHost, Known: true, FailAfter: 3, LastFailureAt: at}
}

func countKind(kinds []aiops.TransitionKind, k aiops.TransitionKind) int {
	n := 0
	for _, x := range kinds {
		if x == k {
			n++
		}
	}
	return n
}

// flap 每 30 秒一轮，一轮失败一轮成功，走 d 这么久
func flap(h *harness, probes *fakeProbes, d time.Duration) {
	for end := h.clock.Add(d); h.clock.Before(end); {
		probes.statuses = []model.ProbeHostStatus{failing(h.clock.Add(30 * time.Second))}
		h.advance(30 * time.Second)
		probes.statuses = []model.ProbeHostStatus{upAfter(h.clock)}
		h.advance(30 * time.Second)
	}
}

// 自带检测「从外面打不开」：进照旧（连续失败够门槛）；出要一段时间里每一次都打得开，中间失败一次重新计时。
// 一半失败的探测（成功一次连续失败就清零、Down 不再为真）下事件一直进行中，不进恢复观察、不记复发
func TestBuiltin_FlappingStaysOpen(t *testing.T) {
	h, probes, _ := builtinHarness(t, down(3))
	h.advance(0)
	if k := h.sink.kinds(); len(k) != 2 {
		t.Fatalf("打不开就开事件：%v", k)
	}
	flap(h, probes, 2*time.Hour)
	k := h.sink.kinds()
	if countKind(k, aiops.TransitionRecoveryStarted) != 0 || countKind(k, aiops.TransitionRecurred) != 0 {
		t.Fatalf("时好时坏期间不算恢复、不记复发：%v", k)
	}

	// 之后一直打得开：满 ProbeRecoverSeconds 才进入恢复观察（不是一般条件的 5 分钟）
	probes.statuses = []model.ProbeHostStatus{upAfter(h.clock.Add(-30 * time.Second))}
	h.advance(30 * time.Second)
	h.advance(clearHold)
	if k := h.sink.kinds(); countKind(k, aiops.TransitionRecoveryStarted) != 0 {
		t.Fatalf("打得开 5 分钟还不算恢复：%v", k)
	}
	h.advance(probeRecover - clearHold)
	if k := h.sink.kinds(); countKind(k, aiops.TransitionRecoveryStarted) != 1 {
		t.Fatalf("每一次都打得开满 %d 秒进入恢复观察：%v", model.ProbeRecoverSeconds, k)
	}
}

// 两轮判断之间失败过一次（这一轮看到的最近一次又打得开）：同样重新计时
func TestBuiltin_FailureBetweenTicksRestartsRecovery(t *testing.T) {
	h, probes, _ := builtinHarness(t, down(3))
	h.advance(0)
	probes.statuses = []model.ProbeHostStatus{up()}
	h.advance(30 * time.Second)
	h.advance(8 * time.Minute)
	probes.statuses = []model.ProbeHostStatus{upAfter(h.clock.Add(10 * time.Second))} // 下一轮之前失败过一次
	h.advance(30 * time.Second)
	probes.statuses = []model.ProbeHostStatus{up()}
	h.advance(5 * time.Minute)
	if k := h.sink.kinds(); countKind(k, aiops.TransitionRecoveryStarted) != 0 {
		t.Fatalf("中间失败过一次：重新计时 %v", k)
	}
	h.advance(probeRecover)
	if k := h.sink.kinds(); countKind(k, aiops.TransitionRecoveryStarted) != 1 {
		t.Fatalf("之后满时长进入恢复观察：%v", k)
	}
}

// 用户自己建的「从外面连续失败次数」条件与自带检测同一条路：时好时坏同样不算恢复
func TestCondition_ProbeFlappingStaysOpen(t *testing.T) {
	h := newHarness(t)
	h.snaps.snap = routedSnap()
	probes := &fakeProbes{statuses: []model.ProbeHostStatus{down(4)}}
	h.svc.SetProbes(probes)
	if _, err := h.svc.Create(context.Background(), probeInput("probe.consecutive_failures", model.ConditionOpAbove, 3), "alice"); err != nil {
		t.Fatal(err)
	}
	h.advance(30 * time.Second)
	if k := h.sink.kinds(); len(k) != 2 {
		t.Fatalf("过线开事件：%v", k)
	}
	flap(h, probes, time.Hour)
	if k := h.sink.kinds(); countKind(k, aiops.TransitionRecoveryStarted) != 0 {
		t.Fatalf("时好时坏期间不算恢复：%v", k)
	}
	probes.statuses = []model.ProbeHostStatus{up()}
	h.advance(30 * time.Second)
	h.advance(probeRecover)
	if k := h.sink.kinds(); countKind(k, aiops.TransitionRecoveryStarted) != 1 {
		t.Fatalf("每一次都打得开满时长进入恢复观察：%v", k)
	}
}

// 别的指标照旧：回到线内 5 分钟进入恢复观察
func TestCondition_OtherMetricsKeepClearHold(t *testing.T) {
	h := newHarness(t)
	h.snaps.snap = snapWith(9)
	if _, err := h.svc.Create(context.Background(), errorRateInput(0), "alice"); err != nil {
		t.Fatal(err)
	}
	h.advance(30 * time.Second)
	h.snaps.snap = snapWith(1)
	h.advance(30 * time.Second)
	h.advance(clearHold)
	if k := h.sink.kinds(); countKind(k, aiops.TransitionRecoveryStarted) != 1 {
		t.Fatalf("错误率回到线内 5 分钟进入恢复观察：%v", k)
	}
}

// 回放与实时同一套：时好时坏的格（有失败、没到门槛）在事件进行中不算回到线内，不多算复发
func TestPreview_ProbeFlappingNotRecurring(t *testing.T) {
	h := newHarness(t)
	t0 := time.Date(2026, 11, 30, 0, 0, 0, 0, time.UTC)
	at := func(i int) string { return t0.Add(time.Duration(i) * 30 * time.Minute).Format(time.RFC3339) }
	pts := []model.ProbeSeriesPoint{{At: at(0), Count: 60, Failed: 60}}
	for i := 1; i <= 12; i++ {
		f := int64(30) // 一半失败
		if i%3 == 0 {
			f = 60 // 隔两格整格失败
		}
		pts = append(pts, model.ProbeSeriesPoint{At: at(i), Count: 60, Failed: f})
	}
	h.svc.SetProbes(&fakeProbes{series: &model.ProbeSeries{Host: shopHost, BucketSeconds: 1800, Points: pts}})
	got, err := h.svc.Preview(context.Background(), probeInput("probe.consecutive_failures", model.ConditionOpAbove, 30))
	if err != nil || !got.Supported || got.FireCount != 1 {
		t.Errorf("时好时坏只算一次触发：%+v %v", got, err)
	}
	// 之后整格都打得开：事件恢复，再整格失败算复发
	pts = append(pts, model.ProbeSeriesPoint{At: at(13), Count: 60, Failed: 0}, model.ProbeSeriesPoint{At: at(14), Count: 60, Failed: 60})
	h.svc.SetProbes(&fakeProbes{series: &model.ProbeSeries{Host: shopHost, BucketSeconds: 1800, Points: pts}})
	got, err = h.svc.Preview(context.Background(), probeInput("probe.consecutive_failures", model.ConditionOpAbove, 30))
	if err != nil || got.FireCount != 2 {
		t.Errorf("真的恢复之后再失败算复发：%+v %v", got, err)
	}
}

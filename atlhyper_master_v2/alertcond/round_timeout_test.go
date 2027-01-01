package alertcond

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// stuckProbes 读探测状态一直等到这一轮的时限用完（用取消代替真等）
type stuckProbes struct {
	fakeProbes
	expire context.CancelFunc
}

func (p *stuckProbes) ProbeStatuses(ctx context.Context, _ string) ([]model.ProbeHostStatus, error) {
	p.expire()
	<-ctx.Done()
	return nil, ctx.Err()
}

// aliveSink 记下写事件变化时手上的时限还有没有剩
type aliveSink struct {
	*fakeSink
	expired int
}

func (s *aliveSink) RecordExternalTransition(ctx context.Context, tr aiops.IncidentTransition, risk *aiops.SubjectRisk) {
	if ctx.Err() != nil {
		s.expired++
	}
	s.fakeSink.RecordExternalTransition(ctx, tr, risk)
}

// 同一轮里读探测状态等到超时，把这一轮的时限用完了：判断进度照样存得进库，重启后「持续 5 分钟」接着算；事件变化也不拿着用完的时限去写
func TestService_ProgressSavedWhenRoundTimesOut(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	if _, err := h.svc.Create(ctx, errorRateInput(300), "alice"); err != nil {
		t.Fatal(err)
	}
	if _, err := h.svc.Create(ctx, probeInput("probe.consecutive_failures", "gt", 2), "alice"); err != nil {
		t.Fatal(err)
	}
	instant := errorRateInput(0) // 一过线就开事件的一条
	instant.Name, instant.Target.Name = "支付错误率", "payment"
	if _, err := h.svc.Create(ctx, instant, "alice"); err != nil {
		t.Fatal(err)
	}
	h.snaps.snap = routedSnap()
	h.snaps.snap.OTel = snapWith(8).OTel
	payment := h.snaps.snap.OTel.APMServices[0]
	payment.Name = "payment"
	h.snaps.snap.OTel.APMServices = append(h.snaps.snap.OTel.APMServices, payment)
	probes, sink := &stuckProbes{}, &aliveSink{fakeSink: h.sink}
	h.svc.SetProbes(probes)
	h.svc.sink = sink
	h.svc.newRound = func(parent context.Context) (context.Context, context.CancelFunc) {
		round, cancel := context.WithCancel(parent)
		probes.expire = cancel
		return round, cancel
	}

	h.advance(0)
	if round := len(h.sink.kinds()); round == 0 || sink.expired != 0 {
		t.Errorf("事件变化用自己的时限写：%d 条里 %d 条拿到的时限已用完", round, sink.expired)
	}
	saved := false
	for _, r := range h.progressRows(t) {
		saved = saved || (r.Phase == "idle" && r.BreachSince != nil)
	}
	if !saved {
		t.Fatalf("过线计时要存进库：%+v", h.progressRows(t))
	}

	before := len(h.sink.kinds())
	h.restart(h.clock.Add(30 * time.Second))
	h.advance(4*time.Minute + 30*time.Second) // 从第一次过线起正好 5 分钟
	if got := len(h.sink.kinds()); got <= before {
		t.Errorf("重启前的过线时间接着算，这时开事件：%v", h.sink.kinds())
	}
}

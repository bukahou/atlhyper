package alertcond

import (
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// 打不开的事件进入恢复观察时带上失败之后第一次打得开的那次探测（服务恢复按它）；
// 回到线内之后又失败过的，按最后一次失败之后的那次；对照：证书快到期不带
func TestBuiltin_RecoveryCarriesFirstProbeOK(t *testing.T) {
	h, probes, _ := builtinHarness(t, down(3))
	h.advance(0)
	firstOK := h.clock.Add(20 * time.Second)
	recovered := func(at time.Time) model.ProbeHostStatus {
		st := up()
		st.LastFailureAt, st.RecoveredAt = at.Add(-30*time.Second), at
		return st
	}
	probes.statuses = []model.ProbeHostStatus{recovered(firstOK)}
	h.advance(30 * time.Second)
	// 之后最后一次失败滚出了最近几次：读数不再带，记下的不变
	probes.statuses = []model.ProbeHostStatus{up()}
	h.advance(probeRecover)
	k := h.sink.kinds()
	if len(k) != 3 || k[2] != aiops.TransitionRecoveryStarted {
		t.Fatalf("进入恢复观察：%v", k)
	}
	if got := h.sink.transitions[2].ProbeOKAt; !got.Equal(firstOK) {
		t.Fatalf("带上失败之后第一次打得开的时刻 %v，实际 %v", firstOK, got)
	}

	// 回到线内之后又失败（两轮之间失败、这一轮又打得开）：重新计时，按这次失败之后的那次
	h2, probes2, _ := builtinHarness(t, down(3))
	h2.advance(0)
	probes2.statuses = []model.ProbeHostStatus{recovered(h2.clock.Add(10 * time.Second))}
	h2.advance(30 * time.Second)
	secondOK := h2.clock.Add(50 * time.Second)
	probes2.statuses = []model.ProbeHostStatus{recovered(secondOK)}
	h2.advance(60 * time.Second) // 这一轮看到回到线内之后又失败过：计时清零
	h2.advance(time.Second)      // 从这一轮重新计
	h2.advance(probeRecover)
	if k := h2.sink.kinds(); len(k) != 3 || !h2.sink.transitions[2].ProbeOKAt.Equal(secondOK) {
		t.Fatalf("又失败过时按最后一次失败之后的那次 %v：%v %v", secondOK, k, h2.sink.transitions[len(k)-1].ProbeOKAt)
	}

	// 对照：证书快到期的事件不带
	cert := model.ProbeHostStatus{Host: shopHost, Known: true, CertKnown: true, CertExpiring: true, CertDaysLeft: 3}
	h3, probes3, gate := builtinHarness(t, cert)
	gate.off[model.DetectorProbeUnreachable] = true
	h3.advance(0)
	probes3.statuses = []model.ProbeHostStatus{{Host: shopHost, Known: true, CertKnown: true, CertDaysLeft: 80, RecoveredAt: h3.clock}}
	for i := 0; i < 12 && len(h3.sink.kinds()) < 3; i++ {
		h3.advance(time.Minute)
	}
	if k := h3.sink.kinds(); len(k) != 3 || k[2] != aiops.TransitionRecoveryStarted || !h3.sink.transitions[2].ProbeOKAt.IsZero() {
		t.Fatalf("证书快到期进入恢复观察不带探测时刻：%v", k)
	}
}

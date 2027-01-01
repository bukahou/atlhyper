package aiops

import (
	"testing"
	"time"
)

// 入口事件开出来时主控看到的探测已经晚了：失败之后第一次打得开的那次早于事件开始，页头的服务恢复照样给出那一刻。
// 对照：按 Pod 就绪记下的早于这一轮不用；上一段（复发前）的探测恢复没删成时不用；晚于这一轮的终点不用
func TestActualRecoveryOf_ProbeOKBeforeRoundStart(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 8, 0, 44, 0, time.UTC)
	now := t0.Add(11 * time.Minute)
	detailOf := func(segments ...IncidentSegment) *IncidentDetail {
		d := &IncidentDetail{}
		d.Subject, d.State, d.StartedAt, d.DurationS, d.RoundStartedAt = IngressEntityKey("shop/gateway"), StateRecovery, t0, 30, t0
		d.Segments = segments
		return d
	}
	probeOK := t0.Add(-9 * time.Second)
	r := ActualRecoveryOf(detailOf(), nil, &RecordedRecovery{At: probeOK, Basis: ActualRecoveryProbeOK}, now)
	if r == nil || r.At == nil || !r.At.Equal(probeOK) || r.Basis != ActualRecoveryProbeOK {
		t.Fatalf("记下的探测恢复早于开始 9 秒也给出：%+v", r)
	}

	// 对照：按 Pod 就绪记下的早于这一轮，不用（主体是入口，快照里也取不到 ⇒ 未知）
	if r := ActualRecoveryOf(detailOf(), nil, &RecordedRecovery{At: probeOK, Basis: ActualRecoveryPodsReady}, now); r == nil || r.At != nil {
		t.Fatalf("Pod 就绪早于这一轮不用：%+v", r)
	}
	// 对照：晚于这一轮的终点（开始 + 30 秒）不用
	if r := ActualRecoveryOf(detailOf(), nil, &RecordedRecovery{At: t0.Add(31 * time.Second), Basis: ActualRecoveryProbeOK}, now); r == nil || r.At != nil {
		t.Fatalf("晚于终点不用：%+v", r)
	}
	// 复发过：上一段结束之前的探测恢复（上一段的值，复发时没删成）不用；上一段结束之后的照常给出
	prevStart, prevEnd := t0.Add(-30*time.Minute), t0.Add(-29*time.Minute)
	recovered := prevEnd.Add(10 * time.Minute)
	segs := []IncidentSegment{{StartedAt: prevStart, EndedAt: &prevEnd, RecoveredAt: &recovered}, {StartedAt: t0}}
	if r := ActualRecoveryOf(detailOf(segs...), nil, &RecordedRecovery{At: prevEnd.Add(-5 * time.Second), Basis: ActualRecoveryProbeOK}, now); r == nil || r.At != nil {
		t.Fatalf("上一段的探测恢复不用：%+v", r)
	}
	if r := ActualRecoveryOf(detailOf(segs...), nil, &RecordedRecovery{At: probeOK, Basis: ActualRecoveryProbeOK}, now); r == nil || r.At == nil || !r.At.Equal(probeOK) {
		t.Fatalf("复发后这一段的探测恢复给出：%+v", r)
	}
}

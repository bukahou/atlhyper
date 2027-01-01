package alertcond

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/severity"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// minuteSnap 一份快照：checkout 每分钟 perMinute 个请求，从 broke 起坏了 bad 这么久，那时失败 share、一个请求多花 slow；now 是这一刻
func minuteSnap(now, broke time.Time, bad time.Duration, perMinute int64, share float64, slow time.Duration) *cluster.ClusterSnapshot {
	row := apm.APMService{Name: "checkout", Namespace: "shop", RPS: float64(perMinute) / 60}
	var sum apm.MinutesTotal
	for i := range 15 {
		start := now.Truncate(time.Minute).Add(-time.Duration(15-i) * time.Minute)
		one := apm.MinuteStats{Start: start.Unix(), Count: perMinute}
		took := 50 * time.Millisecond
		if !start.Before(broke) && start.Before(broke.Add(bad)) {
			one.Errors, took = int64(float64(perMinute)*share), took+slow
		}
		one.SumNs = uint64(perMinute) * uint64(took)
		key := apm.MinuteLatencyKey(start.Unix(), uint64(took))
		one.Latency, _ = apm.EncodeLatencyCounts([]uint16{uint16(key % 1000)}, []uint64{uint64(perMinute)})
		sum.Add(one)
		row.Minutes = append(row.Minutes, one)
	}
	row.SpanCount, row.ErrorCount, row.P95Ms = sum.Count, sum.Errors, sum.QuantileMs(0.95)
	row.SuccessRate = 1 - float64(sum.Errors)/float64(sum.Count)
	return &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{APMServicesAt: now, APMServices: []apm.APMService{row}}}
}

// 用户写的「错误率超过 5%」「P95 超过 300 毫秒」：坏着的时候照样过线；好了以后不再因为前面坏的那一段另开一起
func TestCondition_NotAfterItRecovered(t *testing.T) {
	errors := errorRateInput(300)
	slow := errorRateInput(300)
	slow.Metric, slow.Threshold = "service.p95", ptr(300.0)
	for _, c := range []struct {
		name      string
		input     string // errors / slow
		perMinute int64
		bad       time.Duration
		attached  bool // 同时有系统发现的一起，好了三分钟它就收掉
		opens     bool // 该不该自己开一起
	}{
		{"错误率，坏了二十分钟", "errors", 600, 20 * time.Minute, false, true},
		{"错误率，只坏了四分钟", "errors", 600, 4 * time.Minute, false, false},
		{"错误率，系统已经开着一起", "errors", 600, 20 * time.Minute, true, false},
		{"错误率，请求少，系统已经开着一起", "errors", 10, 20 * time.Minute, true, false},
		{"P95，坏了二十分钟", "slow", 600, 20 * time.Minute, false, true},
		{"P95，系统已经开着一起", "slow", 600, 20 * time.Minute, true, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			h := newHarness(t)
			input := errors
			if c.input == "slow" {
				input = slow
			}
			if _, err := h.svc.Create(context.Background(), input, "alice"); err != nil {
				t.Fatal(err)
			}
			broke := h.clock.Add(time.Minute)
			healed := broke.Add(c.bad)
			var opened []time.Time
			for h.clock.Before(healed.Add(40 * time.Minute)) {
				h.sink.open = nil
				if c.attached && !h.clock.Before(broke.Add(2*time.Minute)) && h.clock.Before(healed.Add(3*time.Minute)) {
					h.sink.open = []*aiops.Incident{{ID: "inc-host", ClusterID: "c1", State: aiops.StateIncident, Subject: "shop/service/checkout", Severity: severity.Critical, StartedAt: broke}}
				}
				at := h.clock.Add(30 * time.Second)
				h.snaps.snap = minuteSnap(at, broke, min(c.bad, at.Sub(broke)), c.perMinute, 0.3, time.Second)
				before := len(h.sink.transitions)
				h.advance(30 * time.Second)
				for _, tr := range h.sink.transitions[before:] {
					if tr.Kind == aiops.TransitionCreated {
						opened = append(opened, h.clock)
					}
				}
			}
			if !c.opens && len(opened) > 0 || c.opens && (len(opened) != 1 || opened[0].After(healed)) {
				t.Errorf("坏到 %s，开于 %v", healed.Format("15:04:05"), opened)
			}
		})
	}
}

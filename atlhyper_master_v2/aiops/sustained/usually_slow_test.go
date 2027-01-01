package sustained

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// plainHours 每个整点小时一百个请求，耗时、错误日志各是多少由 of 说；of 为假 = 没有这一小时
type plainHours func(hour time.Time) (ms, logs float64, ok bool)

func (of plainHours) ServicesHour(_ context.Context, _ string, hour time.Time) (*cluster.ServicesHour, error) {
	ms, logs, ok := of(hour)
	if !ok {
		return nil, nil
	}
	bin := 0
	for bin < simBins-1 && binMs(bin) < ms {
		bin++
	}
	return hourRow([]simSlotData{{n: 100, logs: logs, sum: 100 * ms, bins: map[int]float64{bin: 100}}}, hour), nil
}

const appKey = "shop/service/app@prod"

// 平时就在五秒上下的服务不算坏，到了平时的三倍才算；平时快的、没有平时可比的，过线就算
func TestUsuallySlow(t *testing.T) {
	broke := simEpoch.Add(10*24*time.Hour + 7*time.Minute)
	always := func(ms float64) plainHours {
		return func(time.Time) (float64, float64, bool) { return ms, 0, true }
	}
	for _, tc := range []struct {
		name  string
		hours plainHours
		p99   float64
		usual bool
	}{
		{"平时六秒，现在七秒", always(6000), 7000, true},
		{"平时六秒，现在二十秒", always(6000), 20000, false},
		{"平时两百毫秒，现在六秒", always(200), 6000, false},
		{"没有平时可比", func(time.Time) (float64, float64, bool) { return 0, 0, false }, 6000, false},
		{"前几天里有一天出过故障，不算平时", func(hour time.Time) (float64, float64, bool) {
			if broke.Sub(hour) > 47*time.Hour && broke.Sub(hour) < 50*time.Hour {
				return 9000, 0, true
			}
			return 200, 0, true
		}, 6000, false},
		{"每天这时候跑批，比别的时候慢", func(hour time.Time) (float64, float64, bool) {
			if hour.Hour() == broke.Truncate(time.Hour).Hour() {
				return 6000, 0, true
			}
			return 200, 0, true
		}, 7000, true},
	} {
		if got := NewTracker(tc.hours).UsuallySlow("c1", appKey, appKey, tc.p99, broke); got != tc.usual {
			t.Errorf("%s：平时就这样 = %v，要 %v", tc.name, got, tc.usual)
		}
	}
}

// 坏了好几个小时：出事之后的那几个小时不当平时，一直算坏；中间好了半小时以内的接着算。主控重启后从事件记着的时刻接着算
func TestUsuallySlow_BadHoursAreNotUsual(t *testing.T) {
	broke := simEpoch.Add(24*time.Hour + 7*time.Minute)
	hours := plainHours(func(hour time.Time) (float64, float64, bool) {
		if hour.Before(simEpoch.Add(12 * time.Hour)) {
			return 0, 0, false // 前几天没有：只有变差之前的几个小时可比
		}
		if !hour.Before(broke.Truncate(time.Hour)) {
			return 8000, 0, true
		}
		return 300, 0, true
	})
	tracker := NewTracker(hours)
	for at := broke; at.Before(broke.Add(6 * time.Hour)); at = at.Add(20 * time.Minute) {
		if tracker.UsuallySlow("c1", appKey, appKey, 8000, at) {
			t.Fatalf("坏了 %v：出事之后的小时被当成了平时", at.Sub(broke))
		}
	}
	after := broke.Add(5 * time.Hour)
	restarted := NewTracker(hours)
	restarted.Resume("c1", appKey, aiops.MetricAPMHighP99Latency, nil, broke)
	if restarted.UsuallySlow("c1", appKey, appKey, 8000, after) {
		t.Error("重启后要接着和出事之前的平时比")
	}
	if !NewTracker(hours).UsuallySlow("c1", appKey, appKey, 8000, after) {
		t.Error("对照：没有接上时，坏的那几个小时会被当成平时")
	}
}

// 集群的错误日志同样：平时五分钟就有七百条的，到两千一才算
func TestUsuallyLogging(t *testing.T) {
	at := simEpoch.Add(10 * 24 * time.Hour)
	chatty := NewTracker(plainHours(func(time.Time) (float64, float64, bool) { return 50, 700 * 12, true }))
	if !chatty.UsuallyLogging("c1", 900, at) || chatty.UsuallyLogging("c1", 2200, at) {
		t.Error("平时七百条：九百条不算，两千二百条算")
	}
	quiet := NewTracker(plainHours(func(time.Time) (float64, float64, bool) { return 50, 60, true }))
	if quiet.UsuallyLogging("c1", 600, at) {
		t.Error("平时没几条的，过线就算")
	}
}

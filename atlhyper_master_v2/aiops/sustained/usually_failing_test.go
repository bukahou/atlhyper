package sustained

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

const reportKey = "shop/service/app@prod"

// failingHours 每个整点小时一千个请求，失败的比例由它说
type failingHours func(hour time.Time) float64

func (of failingHours) ServicesHour(_ context.Context, _ string, hour time.Time) (*cluster.ServicesHour, error) {
	return hourRow([]simSlotData{{n: 1000, errs: 1000 * of(hour), sum: 1000 * 50, bins: map[int]float64{40: 1000}}}, hour), nil
}

// 平时就有百分之三失败的服务，六十个请求里失败五个不算；真的变多了的算，坏了几个小时也不把坏的当平时
func TestUsuallyFailing(t *testing.T) {
	broke := simEpoch.Add(10*24*time.Hour + 7*time.Minute)
	hours := failingHours(func(hour time.Time) float64 {
		if !hour.Before(broke.Truncate(time.Hour)) {
			return 0.3
		}
		return 0.03
	})
	tracker := NewTracker(hours)
	if !tracker.UsuallyFailing("c1", reportKey, reportKey, 60, 5, broke) {
		t.Error("平时百分之三：六十个里失败五个是常有的")
	}
	for at := broke; at.Before(broke.Add(5 * time.Hour)); at = at.Add(20 * time.Minute) {
		if tracker.UsuallyFailing("c1", reportKey, reportKey, 60, 18, at) {
			t.Fatalf("坏了 %v：三成失败要算", at.Sub(broke))
		}
	}
	restarted := NewTracker(hours)
	restarted.Resume("c1", reportKey, aiops.MetricAPMHighErrorRate, nil, broke)
	if restarted.UsuallyFailing("c1", reportKey, reportKey, 60, 18, broke.Add(5*time.Hour)) {
		t.Error("重启后要接着和出事之前的平时比")
	}
	if NewTracker(nil).UsuallyFailing("c1", reportKey, reportKey, 60, 5, broke) {
		t.Error("没有平时可比的不拦")
	}
}

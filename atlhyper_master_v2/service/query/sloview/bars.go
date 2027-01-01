package sloview

import (
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/slo"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

// withBars 给每个入口填上最近 7 天的状态条（每 6 小时一格，取快照的 7d 窗口历史）。
// 没有历史时全是 none（还没采到），不是 ok
func withBars(domains []model.DomainSLOResponseV2, otel *cluster.OTelSnapshot, now time.Time) {
	h7 := historyOf(otel, "7d")
	for i := range domains {
		d := &domains[i]
		keys := map[string]bool{}
		for _, s := range d.Services {
			keys[s.ServiceKey] = true
		}
		target := defaultTarget().Availability
		if d.Target != nil {
			target = d.Target.Availability
		}
		d.Bars7d = slo.DomainBars(h7, keys, target, now, 6*time.Hour, 28)
	}
}

func historyOf(otel *cluster.OTelSnapshot, window string) []slomodel.SLOHistoryPoint {
	if otel == nil || otel.SLOWindows == nil || otel.SLOWindows[window] == nil {
		return nil
	}
	return otel.SLOWindows[window].History
}

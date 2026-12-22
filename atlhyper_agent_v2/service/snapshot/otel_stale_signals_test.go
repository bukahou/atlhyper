package snapshot

import (
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

// staleOf 快照里某一路的沿用标记（没有为 nil）
func staleOf(snap *cluster.OTelSnapshot, signal string) *cluster.StaleKind {
	for i := range snap.StaleSignals {
		if snap.StaleSignals[i].Kind == signal {
			return &snap.StaleSignals[i]
		}
	}
	return nil
}

// 服务列表查询失败：补回上一份的标沿用、带上最后一次查到的时刻；失败之后命中缓存照样标着；再查到就不标。
// 第一次就失败、没有可沿用的标不可用；别的几路查到了不标
func TestGetOTelSnapshot_MarksStaleSignals(t *testing.T) {
	s := newDedupService(&dedupCounters{}, nil, nil)
	q := &serviceListRepo{OTelDashboardRepository: s.dashboardRepo}
	s.dashboardRepo = q

	q.fail = true
	first := s.getOTelSnapshot(t.Context())
	if k := staleOf(first, cluster.OTelSignalAPMServices); k == nil || !k.Unavailable || !k.LastSuccessAt.IsZero() {
		t.Fatalf("第一次就失败：应标不可用、没有最后查到的时刻：%+v", first.StaleSignals)
	}

	q.fail, q.latest = false, 10
	s.otelDashboardCacheTime = time.Time{}
	ok := s.getOTelSnapshot(t.Context())
	if len(ok.StaleSignals) != 0 {
		t.Fatalf("全部查到不应有标记：%+v", ok.StaleSignals)
	}
	okAt := s.otelDashboardCacheTime

	q.fail = true
	s.otelDashboardCacheTime = time.Time{}
	reused := s.getOTelSnapshot(t.Context())
	k := staleOf(reused, cluster.OTelSignalAPMServices)
	if k == nil || k.Unavailable || !k.LastSuccessAt.Equal(okAt) || len(reused.APMServices) != 1 {
		t.Fatalf("失败、补回上一份：应标沿用并带最后查到的时刻 %v：%+v，行数 %d", okAt, reused.StaleSignals, len(reused.APMServices))
	}
	if staleOf(reused, cluster.OTelSignalLogs) != nil {
		t.Fatalf("别的几路查到了不标：%+v", reused.StaleSignals)
	}

	cached := s.getOTelSnapshot(t.Context()) // 30 秒内：命中缓存
	if k := staleOf(cached, cluster.OTelSignalAPMServices); k == nil || k.Unavailable {
		t.Fatalf("失败之后命中缓存，缓存里是补回的那份，应照样标沿用：%+v", cached.StaleSignals)
	}

	q.fail = false
	s.otelDashboardCacheTime = time.Time{}
	if again := s.getOTelSnapshot(t.Context()); len(again.StaleSignals) != 0 {
		t.Fatalf("再查到不应有标记：%+v", again.StaleSignals)
	}
}

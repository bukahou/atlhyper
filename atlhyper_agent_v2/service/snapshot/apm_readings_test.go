package snapshot

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/concentrator"
	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
	"AtlHyper/model_v3/slo"
)

// serviceListRepo 服务列表查询可控：失败、成功但为空、成功且带某个最新 span 时间
type serviceListRepo struct {
	repository.OTelDashboardRepository
	fail   bool
	latest int64 // 0 = 成功但窗口里没有服务
	calls  int
}

func (q *serviceListRepo) ListAPMServices(context.Context) ([]apm.APMService, error) {
	q.calls++
	if q.fail {
		return nil, errors.New("query failed")
	}
	if q.latest == 0 {
		return nil, nil // 驱动在没有行时可能给 nil：也是「成功、为空」
	}
	return []apm.APMService{{Namespace: "shop", Name: "checkout", SpanCount: 100, ErrorCount: 100, LatestSpanUnixNano: q.latest}}, nil
}

// apmIngestSink 记下最近一次送进时序的服务行数（-1 = 这一轮没调 Ingest）
type apmIngestSink struct {
	concentrator.TimeSeriesAggregator
	ingested int
}

func (c *apmIngestSink) Ingest(n []metrics.NodeMetrics, s []slo.IngressSLO, a []apm.APMService, ts time.Time) {
	c.ingested = len(a)
	c.TimeSeriesAggregator.Ingest(n, s, a, ts)
}

// 服务列表只在本轮真查到、且最新 span 时间往前走了时进时序：命中缓存、查询失败沿用上一份、
// 失败之后命中缓存、查到同一批请求都不进；成功但为空不沿用上一份；页面照样拿到沿用的那份
func TestGetOTelSnapshot_APMReadingsIngestedOnce(t *testing.T) {
	s := newDedupService(&dedupCounters{}, nil, nil)
	q := &serviceListRepo{OTelDashboardRepository: s.dashboardRepo}
	s.dashboardRepo = q
	sink := &apmIngestSink{TimeSeriesAggregator: concentrator.NewConcentrator()}
	s.conc = sink

	for _, step := range []struct {
		name        string
		cacheHit    bool
		fail        bool
		latest      int64
		wantShown   int
		wantIngest  int
		wantQueried bool
	}{
		{"第一次查到", false, false, 10, 1, 1, true},
		{"命中缓存", true, false, 10, 1, 0, false},
		{"查询失败、沿用上一份", false, true, 10, 1, 0, true},
		{"失败之后命中缓存", true, true, 10, 1, 0, false},
		{"查到同一批请求", false, false, 10, 1, 0, true},
		{"有新请求", false, false, 11, 1, 1, true},
		{"成功但为空", false, false, 0, 0, 0, true},
	} {
		if !step.cacheHit {
			s.otelDashboardCacheTime = time.Time{} // 让这一轮真去查
		}
		q.fail, q.latest = step.fail, step.latest
		calls := q.calls
		sink.ingested = -1
		snap := s.getOTelSnapshot(t.Context())
		raw, err := json.Marshal(snap)
		if err != nil {
			t.Fatal(err)
		}
		var wire cluster.OTelSnapshot
		if err := json.Unmarshal(raw, &wire); err != nil {
			t.Fatal(err)
		}
		if queried := q.calls > calls; queried != step.wantQueried {
			t.Fatalf("%s：这一轮查没查服务列表 %v，应为 %v（用例前提不对）", step.name, queried, step.wantQueried)
		}
		if len(wire.APMServices) != step.wantShown {
			t.Errorf("%s：上报的服务 %d 行，应为 %d", step.name, len(wire.APMServices), step.wantShown)
		}
		if sink.ingested != step.wantIngest {
			t.Errorf("%s：进时序 %d 行，应为 %d", step.name, sink.ingested, step.wantIngest)
		}
		if step.wantShown > 0 && wire.APMServices[0].LatestSpanUnixNano != 10 && wire.APMServices[0].LatestSpanUnixNano != 11 {
			t.Errorf("%s：上报里没带最新 span 时间：%+v", step.name, wire.APMServices[0])
		}
	}
}

package snapshot

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/atlhyper_agent_v2/concentrator"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
)

// fakeSiteHistory 每分钟一个点，请求量 7；查一次要 takes 这么久
type fakeSiteHistory struct {
	calls atomic.Int32
	takes time.Duration
	err   error
}

func (f *fakeSiteHistory) SiteHistory(ctx context.Context, now time.Time, minutes int) ([]cluster.SLOSitePoint, error) {
	f.calls.Add(1)
	select {
	case <-time.After(f.takes):
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if f.err != nil {
		return nil, f.err
	}
	last := now.UTC().Truncate(time.Minute)
	points := make([]cluster.SLOSitePoint, 0, minutes)
	for i := minutes - 1; i >= 0; i-- {
		points = append(points, cluster.SLOSitePoint{Timestamp: last.Add(-time.Duration(i) * time.Minute), RPS: 7})
	}
	return points, nil
}

func serviceWithSiteHistory(f *fakeSiteHistory, ingress []slo.IngressSLO) *snapshotService {
	s := newDedupService(&dedupCounters{}, nil, ingress)
	s.conc = concentrator.NewConcentrator()
	WithSiteHistory(f)(s)
	return s
}

// 重启之后全站曲线从 ClickHouse 补一次：查的时候不挡住快照，补好之前照旧只有新的点；补上之后重启前的一小时都在，现在这一分钟仍是刚量到的
func TestGetOTelSnapshot_BackfillsSiteCurveOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeSiteHistory{takes: 5 * time.Second}
		s := serviceWithSiteHistory(f, []slo.IngressSLO{{ServiceKey: "shop/checkout", RPS: 3}})
		began := time.Now()
		if first := s.getOTelSnapshot(t.Context()); len(first.SLOSiteSeries) != 1 || time.Since(began) > time.Second {
			t.Fatalf("第一份：%d 个点，用了 %v", len(first.SLOSiteSeries), time.Since(began))
		}
		time.Sleep(6 * time.Second)
		series := s.getOTelSnapshot(t.Context()).SLOSiteSeries
		if len(series) != 60 || series[0].RPS != 7 || series[59].RPS != 3 {
			t.Fatalf("补过之后：%d 个点，%+v", len(series), series)
		}
		for range 5 {
			time.Sleep(time.Minute)
			s.getOTelSnapshot(t.Context())
		}
		if n := f.calls.Load(); n != 1 {
			t.Errorf("查了 %d 次，只该查一次", n)
		}
	})
}

// 查不到就算了：曲线从现在长起，不再查第二次
func TestGetOTelSnapshot_BackfillFailureGivesUp(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeSiteHistory{err: errors.New("timeout")}
		s := serviceWithSiteHistory(f, []slo.IngressSLO{{ServiceKey: "shop/checkout", RPS: 3}})
		for range 3 {
			s.getOTelSnapshot(t.Context())
			time.Sleep(time.Minute)
		}
		if got := len(s.getOTelSnapshot(t.Context()).SLOSiteSeries); got > 4 || f.calls.Load() != 1 {
			t.Errorf("%d 个点，查了 %d 次", got, f.calls.Load())
		}
	})
}

// 还没查到入口数据（ClickHouse 刚起、没有流量）时先不补：等查得到了再补那一次
func TestGetOTelSnapshot_BackfillWaitsForIngress(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeSiteHistory{}
		s := serviceWithSiteHistory(f, nil)
		s.getOTelSnapshot(t.Context())
		time.Sleep(time.Second)
		if n := f.calls.Load(); n != 0 {
			t.Errorf("没有入口数据时查了 %d 次", n)
		}
	})
}

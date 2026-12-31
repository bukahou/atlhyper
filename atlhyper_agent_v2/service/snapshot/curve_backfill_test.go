package snapshot

import (
	"context"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"AtlHyper/atlhyper_agent_v2/concentrator"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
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

// fakeNodeHistory 每台节点每分钟一个点；takes 查一台要多久；without 里的这几样查不到（空的）；gap 分钟前的那一个点只有 CPU
type fakeNodeHistory struct {
	calls   []string
	at      time.Time
	without []string
	gap     int
	takes   time.Duration
}

func (f *fakeNodeHistory) GetNodeMetricsHistory(_ context.Context, name string, from, to time.Time) (map[string][]metrics.Point, error) {
	f.calls = append(f.calls, name)
	time.Sleep(f.takes)
	if name == "node-2" {
		return nil, errors.New("timeout")
	}
	out := map[string][]metrics.Point{}
	for key, v := range map[string]float64{"cpu": 11, "cpuUser": 7, "cpuSystem": 3, "cpuIOWait": 1, "memory": 22, "disk": 33, "temp": 44, "memPressure": 1,
		"diskIO": 5000, "diskRead": 2000, "diskWrite": 3000, "network": 7000, "netRx": 6000, "netTx": 1000} {
		out[key] = []metrics.Point{}
		if slices.Contains(f.without, key) {
			continue
		}
		for i := int(to.Sub(from)/time.Minute) - 1; i >= 0; i-- {
			if f.gap == 0 || i != f.gap || key == "cpu" {
				out[key] = append(out[key], metrics.Point{Timestamp: f.at.Truncate(time.Minute).Add(-time.Duration(i) * time.Minute), Value: v})
			}
		}
	}
	return out, nil
}

func liveNode(name string) metrics.NodeMetrics {
	n := metrics.NodeMetrics{NodeName: name, CPU: metrics.NodeCPU{UsagePct: 90}, Memory: metrics.NodeMemory{UsagePct: 80}}
	n.Temperature.CPUTempC = 60
	return n
}

// 重启之后各节点的曲线从 ClickHouse 补一次：重启前的一小时都在，现在这一分钟仍是刚量到的；一台查不到不影响别的
func TestGetOTelSnapshot_BackfillsNodeCurvesOnce(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		f := &fakeNodeHistory{at: time.Now(), takes: time.Second} // 查得比第一份快照慢：补上的不会赶在它前面
		s := newDedupService(&dedupCounters{}, []metrics.NodeMetrics{liveNode("node-1"), liveNode("node-2")}, nil)
		s.conc = concentrator.NewConcentrator()
		WithNodeHistory(f)(s)
		if first := s.getOTelSnapshot(t.Context()).NodeMetricsSeries; len(first) != 2 || len(first[0].Points) != 1 {
			t.Fatalf("第一份只有刚量到的：%+v", first)
		}
		time.Sleep(3 * time.Second) // 两台都查完
		synctest.Wait()
		got := map[string][]cluster.NodeMetricsPoint{}
		for _, one := range s.getOTelSnapshot(t.Context()).NodeMetricsSeries {
			got[one.NodeName] = one.Points
		}
		if len(got["node-1"]) != 60 || len(got["node-2"]) != 1 {
			t.Fatalf("补过之后：node-1 %d 个点，node-2 %d 个", len(got["node-1"]), len(got["node-2"]))
		}
		old, now := got["node-1"][0], got["node-1"][59]
		if old.CPUPct != 11 || old.MemPct != 22 || old.DiskPct != 33 || old.CPUTempC != 44 || old.MemSomePct != 1 || old.DiskReadBps != 2000 || old.DiskWriteBps != 3000 || old.NetRxBps != 6000 || old.NetTxBps != 1000 {
			t.Errorf("重启之前的一个点：%+v", old)
		}
		if old.UserPct != 7 || old.SystemPct != 3 || old.IOWaitPct != 1 {
			t.Errorf("CPU 用在哪也补上：%+v", old)
		}
		if now.CPUPct != 90 || now.CPUTempC != 60 {
			t.Errorf("现在这一分钟是刚量到的：%+v", now)
		}
		time.Sleep(5 * time.Minute)
		s.getOTelSnapshot(t.Context())
		synctest.Wait()
		if len(f.calls) != 2 {
			t.Errorf("每台只查一次：%v", f.calls)
		}
	})
}

// 查得不全的不拿 0 充数：某一分钟缺一样，不给这个点；现在量得到、历史里整段没有的，整台不补；现在也没有的（没有温度传感器）照补
func TestNodeHistory_PartialIsNotZero(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		for _, c := range []struct {
			name    string
			without []string
			gap     int
			sensor  bool
			want    int
		}{
			{"中间一分钟只有 CPU", nil, 7, true, 59},
			{"温度没有查到", []string{"temp"}, 0, true, 0},
			{"这台没有温度传感器", []string{"temp"}, 0, false, 60},
		} {
			live := liveNode("node-1")
			if !c.sensor {
				live.Temperature.CPUTempC = 0
			}
			s := &snapshotService{}
			WithNodeHistory(&fakeNodeHistory{at: time.Now(), without: c.without, gap: c.gap})(s)
			points, err := s.nodeHistory(t.Context(), &live)
			if len(points) != c.want || (err != nil) != (c.want == 0) {
				t.Errorf("%s：%d 个点 %v，要 %d", c.name, len(points), err, c.want)
			}
		}
	})
}

package chain

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

type fakeProbes struct {
	series   map[string]*model.ProbeSeries
	err      error
	asked    []string
	from, to time.Time
	bucket   time.Duration
}

func (f *fakeProbes) ProbeSeriesBetween(_ context.Context, _, host string, from, to time.Time, bucket time.Duration) (*model.ProbeSeries, error) {
	f.asked = append(f.asked, host)
	f.from, f.to, f.bucket = from, to, bucket
	return f.series[host], f.err
}

// 入口有域名时最上面加一行「外部」：画从外面打开的总耗时，第一格失败标起点；一个域名只一行
func TestWithExternal(t *testing.T) {
	ing := member("shop", "ingress", "web")
	svc := member("shop", "service", "web")
	detail := detailOf(svc.EntityKey, ing, svc)
	snap := snapWithSeries()
	snap.Routes = cluster.HostRoutesFrom(map[string][]string{"shop.example.com": {"shop/web"}})
	now := t0.Add(time.Hour)
	c := Build(context.Background(), detail, nil, snap, nil, now)

	series := &model.ProbeSeries{Host: "shop.example.com", Points: []model.ProbeSeriesPoint{
		{At: "2026-11-30T05:00:00Z", Count: 2, TotalMs: 120},
		{At: "2026-11-30T05:02:00Z", Count: 2, Failed: 2, TotalMs: 3000},
	}}
	probes := &fakeProbes{series: map[string]*model.ProbeSeries{"shop.example.com": series}}
	WithExternal(context.Background(), c, detail, nil, probes, now)

	if len(c.Lanes) != 3 || c.Lanes[0].Type != "external" {
		t.Fatalf("外部排最上面：%+v", c.Lanes)
	}
	ext := c.Lanes[0]
	if ext.Entity.Host != "shop.example.com" || ext.Entity.Name != "shop.example.com" || ext.Metric == nil || ext.Metric.Key != model.ChainMetricExternalTotal || ext.Metric.Unit != "ms" {
		t.Fatalf("外部一行：%+v", ext)
	}
	if ext.OnsetIndex == nil || c.Timestamps[*ext.OnsetIndex] != "2026-11-30T05:02:00Z" || ext.Role != model.ChainRolePropagated {
		t.Errorf("第一格失败标起点：%+v", ext)
	}
	if ext.Current == nil || ext.Current.Value != 3000 || ext.Note != model.ChainNoteOnset {
		t.Errorf("现在的值与右侧那句：%+v %s", ext.Current, ext.Note)
	}
	if probes.bucket != time.Minute || probes.from.Format(time.RFC3339) != c.Window.From {
		t.Errorf("按时间轴的步长、从时间轴起点取：%v %v", probes.bucket, probes.from)
	}
}

// 不取曲线（取一环证据时）也排出这一行；探测读不到时标 query_failed；没有域名的入口不加
func TestWithExternal_NoSeries(t *testing.T) {
	ing := member("shop", "ingress", "web")
	detail := detailOf(ing.EntityKey, ing, member("shop", "ingress", "nohost"))
	snap := snapWithSeries()
	snap.Routes = cluster.HostRoutesFrom(map[string][]string{"shop.example.com": {"shop/web"}})
	now := t0.Add(time.Hour)

	light := Build(context.Background(), detail, nil, snap, nil, now)
	WithExternal(context.Background(), light, detail, nil, nil, now)
	if light.Lanes[0].Type != "external" || light.Lanes[0].Metric != nil || countType(light, "external") != 1 {
		t.Errorf("不取曲线也排出这一行，只一行：%+v", light.Lanes)
	}

	failing := Build(context.Background(), detail, nil, snap, nil, now)
	WithExternal(context.Background(), failing, detail, nil, &fakeProbes{err: errors.New("agent 超时")}, now)
	if l := failing.Lanes[0]; l.Status != "unavailable" || l.Reason != model.ChainReasonQueryFailed {
		t.Errorf("探测读不到：%+v", l)
	}
}

func countType(c *model.IncidentChain, typ string) int {
	n := 0
	for _, l := range c.Lanes {
		if l.Type == typ {
			n++
		}
	}
	return n
}

// 外部一行第一格失败时，也算比源头晚多久（按格的起点）
func TestWithExternal_DelayFromRoot(t *testing.T) {
	ing := member("shop", "ingress", "web")
	svc := member("shop", "service", "web")
	detail := detailOf(svc.EntityKey, ing, svc)
	snap := snapWithSeries()
	snap.Routes = cluster.HostRoutesFrom(map[string][]string{"shop.example.com": {"shop/web"}})
	now := t0.Add(time.Hour)
	signals := []aiops.MemberSignal{{EntityKey: svc.EntityKey, Metric: "latency_p95", FirstSeen: t0.Add(time.Minute)}}
	c := Build(context.Background(), detail, signals, snap, nil, now)
	series := &model.ProbeSeries{Host: "shop.example.com", Points: []model.ProbeSeriesPoint{{At: "2026-11-30T05:03:00Z", Count: 2, Failed: 1, TotalMs: 900}}}
	WithExternal(context.Background(), c, detail, signals, &fakeProbes{series: map[string]*model.ProbeSeries{"shop.example.com": series}}, now)
	ext := c.Lanes[0]
	if ext.Type != "external" || ext.DelayFromRootSeconds == nil || *ext.DelayFromRootSeconds != 120 {
		t.Errorf("外部比源头晚 2 分钟：%+v", ext)
	}
}

// 外部一行只取事件那一段（时间轴的起止），与现在隔多久无关：9 分钟的事件过了一天照样取得到
func TestWithExternal_OnlyTheIncidentWindow(t *testing.T) {
	ing := member("shop", "ingress", "web")
	detail := detailOf(ing.EntityKey, ing)
	snap := snapWithSeries()
	snap.Routes = cluster.HostRoutesFrom(map[string][]string{"shop.example.com": {"shop/web"}})
	now := t0.Add(25 * time.Hour)
	c := Build(context.Background(), detail, nil, snap, nil, now)
	series := &model.ProbeSeries{Host: "shop.example.com", Points: []model.ProbeSeriesPoint{{At: "2026-11-30T05:01:00Z", Count: 2, TotalMs: 80}}}
	probes := &fakeProbes{series: map[string]*model.ProbeSeries{"shop.example.com": series}}
	WithExternal(context.Background(), c, detail, nil, probes, now)
	ext := c.Lanes[0]
	from, _ := time.Parse(time.RFC3339, c.Window.From)
	last, _ := time.Parse(time.RFC3339, c.Window.To)
	if ext.Status != "ok" || !probes.from.Equal(from) || !probes.to.Equal(last.Add(time.Minute)) || probes.bucket != time.Minute {
		t.Errorf("只取事件那一段：%s %s，问的是 %v – %v 每格 %v", ext.Status, ext.Reason, probes.from, probes.to, probes.bucket)
	}
	// 早于保留期：不问，写明原因
	old := &fakeProbes{}
	c = Build(context.Background(), detail, nil, snap, nil, t0.Add(9*24*time.Hour))
	WithExternal(context.Background(), c, detail, nil, old, t0.Add(9*24*time.Hour))
	if l := c.Lanes[0]; l.Reason != model.ChainReasonBeyondRetention || len(old.asked) != 0 {
		t.Errorf("早于保留期：%s，问了 %v", l.Reason, old.asked)
	}
}

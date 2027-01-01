package chain

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/mq"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
)

// fakeHistory 按格给历史曲线，记下被问了什么
type fakeHistory struct {
	mu                sync.Mutex // 各环并发地问
	err               error
	services, ingress int
	edgeNamespaces    []string
	from, to          time.Time
	step              time.Duration
	servicePoints     []apm.TimePoint
	ingressPoints     []slo.SLOHistoryPoint
	edges             []apm.EdgeTimeSeries
	callers           []apm.CallerEdgeSeries // 非空时当成新版 Agent（带调用一侧的按格统计）
}

func (f *fakeHistory) ServiceSeries(_ context.Context, _, ns, svc string, from, to time.Time, step time.Duration) (*apm.ServiceTimeSeries, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.services++
	f.from, f.to, f.step = from, to, step
	if f.err != nil {
		return nil, f.err
	}
	return &apm.ServiceTimeSeries{Service: svc, Namespace: ns, Points: f.servicePoints}, nil
}

func (f *fakeHistory) IngressSeries(_ context.Context, _ string, from, to time.Time, step time.Duration) ([]slo.SLOHistoryPoint, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.ingress++
	if f.err != nil {
		return nil, f.err
	}
	return f.ingressPoints, nil
}

func (f *fakeHistory) EdgeSeries(_ context.Context, _, ns string, from, to time.Time, step time.Duration) (*apm.EdgeSeries, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.edgeNamespaces = append(f.edgeNamespaces, ns)
	if f.err != nil {
		return nil, f.err
	}
	return &apm.EdgeSeries{Edges: f.edges, Callers: f.callers, CallerSide: len(f.callers) > 0}, nil
}

// 一起 10 小时前、20 分钟的事件：快照只有最近 1 小时
func oldIncident(members ...aiops.IncidentMember) (*aiops.IncidentDetail, time.Time) {
	d := detailOf(members[0].EntityKey, members...)
	return d, t0.Add(10 * time.Hour)
}

// recentSnap 快照里只有 now 之前 1 小时的点（与线上一致）
func recentSnap(now time.Time) *cluster.ClusterSnapshot {
	snap := snapWithSeries()
	for i := range snap.OTel.APMTimeSeries {
		for j := range snap.OTel.APMTimeSeries[i].Points {
			snap.OTel.APMTimeSeries[i].Points[j].Timestamp = now.Add(time.Duration(j-60) * time.Minute)
		}
	}
	for i := range snap.OTel.NodeMetricsSeries {
		for j := range snap.OTel.NodeMetricsSeries[i].Points {
			snap.OTel.NodeMetricsSeries[i].Points[j].Timestamp = now.Add(time.Duration(j-60) * time.Minute)
		}
	}
	return snap
}

func TestHistory_PastIncidentDrawsItsOwnWindow(t *testing.T) {
	svc, ing, node := member("shop", "service", "checkout"), member("shop", "ingress", "checkout"), member("", "node", "worker-1")
	d, now := oldIncident(svc, ing, node)
	h := &fakeHistory{
		servicePoints: []apm.TimePoint{{Timestamp: t0, P95Ms: 120}, {Timestamp: t0.Add(5 * time.Minute), P95Ms: 900}},
		ingressPoints: []slo.SLOHistoryPoint{{Timestamp: t0.Add(time.Minute), ServiceKey: slo.ServiceKey("shop", "checkout"), ErrorRate: 12.5}, {Timestamp: t0, ServiceKey: "other/x", ErrorRate: 99}},
		edges: []apm.EdgeTimeSeries{
			{Source: "shop/checkout", Target: "shop/payment", Kind: "service", Calls: 50, Points: []apm.EdgePoint{{At: t0.Add(2 * time.Minute), Calls: 5, P95Ms: 300}}},
			{Source: "shop/checkout", Target: "mysql:orders", Kind: "database", Calls: 80, Points: []apm.EdgePoint{{At: t0, Calls: 8, P95Ms: 4}}},
			{Source: "other/web", Target: "shop/payment", Kind: "service", Calls: 999},
		},
	}
	c := Build(context.Background(), d, nil, recentSnap(now), nil, now)
	WithHistory(context.Background(), c, d, h, nil, now)

	from, _ := time.Parse(time.RFC3339, c.Window.From)
	last, _ := time.Parse(time.RFC3339, c.Window.To)
	if h.services != 1 || h.ingress != 1 || len(h.edgeNamespaces) != 1 || h.edgeNamespaces[0] != "shop" {
		t.Fatalf("每类各问一次（依赖按调用方的命名空间）：服务 %d、入口 %d、依赖 %v", h.services, h.ingress, h.edgeNamespaces)
	}
	if !h.from.Equal(from) || !h.to.Equal(last.Add(time.Minute)) || h.step != time.Minute {
		t.Errorf("按事件自己的时间轴取：%v – %v，每格 %v；时间轴 %s – %s", h.from, h.to, h.step, c.Window.From, c.Window.To)
	}
	s := lane(c, "checkout")
	for _, l := range c.Lanes {
		if l.Type == "service" {
			s = &l
		}
	}
	if s.Status != "ok" || s.Metric == nil || s.Metric.Key != model.ChainMetricServiceP95 || s.Values[8] == nil || *s.Values[8] != 120 || s.Values[13] == nil || *s.Values[13] != 900 {
		t.Errorf("服务一行：%+v", s)
	}
	var in *model.ChainLane
	for i := range c.Lanes {
		if c.Lanes[i].Type == "ingress" {
			in = &c.Lanes[i]
		}
	}
	if in == nil || in.Status != "ok" || in.Values[9] == nil || *in.Values[9] != 12.5 || in.Values[8] != nil {
		t.Errorf("入口一行只取它自己的错误率：%+v", in)
	}
	if n := lane(c, "worker-1"); n.Status != "unavailable" || n.Reason != model.ChainReasonNoHistory {
		t.Errorf("节点只有快照的最近 1 小时：%+v", n)
	}
	deps := []string{}
	for _, l := range c.Lanes {
		if l.Type == "dependency" {
			deps = append(deps, l.Entity.Name)
		}
	}
	if fmt.Sprint(deps) != "[mysql:orders payment]" {
		t.Fatalf("依赖按那一段的调用关系挑（调用最多的在前，不是成员的调用方不算）：%v", deps)
	}
	if p := lane(c, "payment"); p.Values[10] == nil || *p.Values[10] != 300 || p.Via != "shop/checkout" || p.Status != "ok" {
		t.Errorf("依赖一行：%+v", p)
	}
}

func TestHistory_ReasonsWhenNotDrawn(t *testing.T) {
	svc := member("shop", "service", "checkout")
	cases := []struct {
		name string
		err  error
		now  time.Duration
		want string
		asks int
	}{
		{"Agent 不在线", fmt.Errorf("x: %w", model.ErrClusterOffline), 10 * time.Hour, model.ChainReasonAgentOffline, 1},
		{"等结果超时", fmt.Errorf("wait: %w", mq.ErrWaitTimeout), 10 * time.Hour, model.ChainReasonTimeout, 1},
		{"Agent 那边超时", &codedErr{"timeout"}, 10 * time.Hour, model.ChainReasonTimeout, 1},
		{"查询出错", errors.New("boom"), 10 * time.Hour, model.ChainReasonQueryFailed, 1},
		{"查到了但没有点", nil, 10 * time.Hour, model.ChainReasonNoSeries, 1},
		{"早于保留期", nil, 9 * 24 * time.Hour, model.ChainReasonBeyondRetention, 0},
	}
	for _, c := range cases {
		d := detailOf(svc.EntityKey, svc)
		h := &fakeHistory{err: c.err}
		now := t0.Add(c.now)
		ch := Build(context.Background(), d, nil, recentSnap(now), nil, now)
		WithHistory(context.Background(), ch, d, h, nil, now)
		if l := lane(ch, "checkout"); l.Status != "unavailable" || l.Reason != c.want || l.Metric != nil || h.services != c.asks {
			t.Errorf("%s：%s / %s，问了 %d 次", c.name, l.Status, l.Reason, h.services)
		}
	}
	// 时间轴太长（超过一次能取的格数）：不问
	d := detailOf(svc.EntityKey, svc)
	d.DurationS = 6 * 24 * 3600
	h := &fakeHistory{}
	ch := Build(context.Background(), d, nil, nil, nil, t0.Add(6*24*time.Hour+time.Hour))
	WithHistory(context.Background(), ch, d, h, nil, t0.Add(6*24*time.Hour+time.Hour))
	if l := lane(ch, "checkout"); l.Reason != model.ChainReasonTooLong || h.services != 0 {
		t.Errorf("太长：%s，问了 %d 次", l.Reason, h.services)
	}
}

// 快照盖住整条时间轴的事件照旧用快照，不经 Agent
// 最近 1 小时内的事件也按事件自己的时间轴另取（不用快照里「最近 15 分钟」的滚动汇总）：同一起事件什么时候看，曲线都一样
func TestHistory_RecentIncidentDrawsItsOwnWindowToo(t *testing.T) {
	svc := member("shop", "service", "checkout")
	d := detailOf(svc.EntityKey, svc)
	h := &fakeHistory{servicePoints: []apm.TimePoint{{Timestamp: t0, P95Ms: 120}}}
	now := t0.Add(30 * time.Minute)
	c := Build(context.Background(), d, nil, snapWithSeries(), nil, now)
	WithHistory(context.Background(), c, d, h, nil, now)
	l := lane(c, "checkout")
	if h.services != 1 || l.Status != "ok" || l.Values[8] == nil || *l.Values[8] != 120 {
		t.Errorf("快照盖得住也按时间轴另取：问了 %d 次，%+v", h.services, l)
	}
}

type codedErr struct{ code string }

func (e *codedErr) Error() string      { return "agent: " + e.code }
func (e *codedErr) ResultCode() string { return e.code }

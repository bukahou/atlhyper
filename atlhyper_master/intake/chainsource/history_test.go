package chainsource

import (
	"context"
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/slo"
)

// 历史曲线按故障链的起止与格宽发给 Agent，参数能过校验；已经过去的一段缓存 10 分钟，还在进行的 30 秒
func TestHistoryQueries(t *testing.T) {
	q := &fakeQuerier{out: apm.ServiceTimeSeries{Points: []apm.TimePoint{{P95Ms: 12}}}}
	r := NewAgentEvidenceReader(q)
	r.now = func() time.Time { return to.Add(time.Hour) }
	s, err := r.ServiceSeries(context.Background(), "c1", "shop", "web", from, to, 5*time.Minute)
	p, _ := q.params.(command.QueryTracesParams)
	if err != nil || len(s.Points) != 1 || p.SubAction != command.TraceServiceSeries || p.StepSeconds != 300 || p.Service != "web" || p.Namespace != "shop" ||
		p.StartTime != "2026-12-04T05:00:00Z" || p.Validate() != nil || q.ttl != settledTTL {
		t.Errorf("服务：%+v %v %+v ttl=%v", s, err, p, q.ttl)
	}

	q.out = []slo.SLOHistoryPoint{{ServiceKey: "shop/web", ErrorRate: 3}}
	r.now = func() time.Time { return to }
	ing, err := r.IngressSeries(context.Background(), "c1", from, to, time.Minute)
	m, _ := q.params.(command.QueryMetricsParams)
	if err != nil || len(ing) != 1 || q.action != command.ActionQueryMetrics || m.SubAction != command.MetricsIngressSeries || m.StepSeconds != 60 || m.Validate() != nil || q.ttl != liveHistoryTTL {
		t.Errorf("入口：%+v %v %+v ttl=%v", ing, err, m, q.ttl)
	}

	q.out = apm.EdgeSeries{Edges: []apm.EdgeTimeSeries{{Source: "shop/web", Target: "shop/db"}}}
	e, err := r.EdgeSeries(context.Background(), "c1", "shop", from, to, time.Minute)
	p, _ = q.params.(command.QueryTracesParams)
	if err != nil || len(e.Edges) != 1 || p.SubAction != command.TraceEdgeSeries || p.Namespace != "shop" || p.Validate() != nil {
		t.Errorf("依赖：%+v %v %+v", e, err, p)
	}
}

package query

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/insight"
	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/api/query/sloview"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/atlhyper_master/shared/slo"
	"AtlHyper/model/cluster"
	"AtlHyper/model/probe"
	slomodel "AtlHyper/model/slo"
)

// fixtureEntry SLO 页假数据里的一个网址：背后的服务、最近 7 天与 3 天各多少请求、错了几次、P95
type fixtureEntry struct {
	host       string
	backends   []slomodel.IngressSLO
	recentRate float64 // 最近 3 天的出错比例是整个 7 天的几倍
	badBars    []int   // 7 天的状态条里没达标的格（一共 28 格）
	probe      *model.ProbeItem
}

func fixtureBackend(service string, total, bad int64, p95 float64) slomodel.IngressSLO {
	return slomodel.IngressSLO{ServiceKey: "shop/" + service, DisplayName: service, TotalRequests: total, TotalErrors: bad, SuccessRate: 100 - float64(bad)/float64(total)*100, P95Ms: p95, P99Ms: p95 * 2}
}

func fixtureProbe(host, state, tag string, at time.Time, change func(*model.ProbeItem)) *model.ProbeItem {
	it := &model.ProbeItem{Host: host, EnvGroup: "production", Path: "/", Expect: probe.Expect2xx, State: state, FailAfter: 3, Tag: tag,
		Last: &model.ProbeLast{At: at.Add(-30 * time.Second).Format(time.RFC3339), Scheme: probe.SchemeHTTPS, StatusCode: 200, PhasesMs: probe.Phases{DNS: 3, Connect: 11, TLS: 24, TTFB: 142}, TotalMs: 180},
		Cert: &model.ProbeCert{NotAfter: at.AddDate(0, 0, 61).Format(time.RFC3339), DaysLeft: 61}}
	for i := range model.ProbeBarCount {
		it.Bars = append(it.Bars, model.ProbeBar{From: at.Add(-time.Duration(model.ProbeBarCount-i) * 30 * time.Minute).Format(time.RFC3339), State: model.ProbeBarOK})
	}
	if change != nil {
		change(it)
	}
	return it
}

// fixtureSLOSource 按 entries 给出快照、路由与探测
type fixtureSLOSource struct {
	entries []fixtureEntry
	at      time.Time
}

func (f fixtureSLOSource) window(share, badTimes float64) *slomodel.SLOWindowData {
	w := &slomodel.SLOWindowData{}
	for _, e := range f.entries {
		for _, b := range e.backends {
			b.TotalRequests, b.TotalErrors = int64(float64(b.TotalRequests)*share), int64(float64(b.TotalErrors)*share*badTimes*max(e.recentRate, 0))
			w.Current = append(w.Current, b)
		}
	}
	return w
}

func (f fixtureSLOSource) GetOTelSnapshot(context.Context, string) (*cluster.OTelSnapshot, error) {
	week := &slomodel.SLOWindowData{}
	for _, e := range f.entries {
		week.Current = append(week.Current, e.backends...)
	}
	return &cluster.OTelSnapshot{SLOWindows: map[string]*slomodel.SLOWindowData{"1h": f.window(1.0/168, 1), "6h": f.window(6.0/168, 1), "24h": f.window(1.0/7, 1), "3d": f.window(3.0/7, 1), "7d": week}}, nil
}

func (f fixtureSLOSource) GetOTelTimeline(context.Context, string, time.Time) ([]cluster.OTelEntry, error) {
	return nil, nil
}

func (f fixtureSLOSource) GetSLOAllDomains(context.Context, string) (hosts []string, err error) {
	for _, e := range f.entries {
		if e.backends != nil || e.probe == nil {
			hosts = append(hosts, e.host)
		}
	}
	return hosts, nil
}

func (f fixtureSLOSource) GetSLORouteMappingByServiceKey(context.Context, string, string) (*model.SLORouteMapping, error) {
	return nil, nil
}

func (f fixtureSLOSource) GetSLORouteMappingsByDomain(_ context.Context, _, host string) (out []*model.SLORouteMapping, err error) {
	for _, e := range f.entries {
		for _, b := range e.backends {
			if e.host == host {
				out = append(out, &model.SLORouteMapping{Domain: host, PathPrefix: "/", ServiceKey: b.ServiceKey, ServiceName: b.DisplayName, Namespace: "shop", ServicePort: 80, IngressName: "shop", TLS: true})
			}
		}
	}
	return out, nil
}

func (f fixtureSLOSource) GetSLOTargets(context.Context, string) (out []model.SLOTargetResponse, err error) {
	for _, e := range f.entries {
		out = append(out, model.SLOTargetResponse{Host: e.host, AvailabilityTarget: 99.9, P95LatencyTarget: 300, WindowDays: 7})
	}
	return out, nil
}

func (f fixtureSLOSource) List(context.Context, string) (*model.ProbeList, error) {
	list := &model.ProbeList{}
	for _, e := range f.entries {
		if e.probe != nil {
			list.Items = append(list.Items, *e.probe)
		}
	}
	return list, nil
}

func (f fixtureSLOSource) GetSLOPage(ctx context.Context, clusterID, window, envGroup string) (*model.SLODomainsResponseV2, error) {
	page, err := sloview.Page(ctx, f, f, clusterID, window, sloview.Environments{Only: envGroup, Of: func(model.DomainSLOResponseV2) string { return "production" }}, func(ref string) string { return ref })
	if err != nil {
		return nil, err
	}
	for i := range page.Domains { // 状态条按固定的那一刻算，结果不随运行那天变
		d := &page.Domains[i]
		e := f.entries[slices.IndexFunc(f.entries, func(e fixtureEntry) bool { return e.host == d.Domain })]
		var history []slomodel.SLOHistoryPoint
		keys := map[string]bool{}
		for _, b := range e.backends {
			keys[b.ServiceKey] = true
			for bar := range 28 {
				p := slomodel.SLOHistoryPoint{Timestamp: f.at.Truncate(6 * time.Hour).Add(-time.Duration(27-bar) * 6 * time.Hour), ServiceKey: b.ServiceKey, Availability: 100, TotalRequests: b.TotalRequests/28 + 1}
				if slices.Contains(e.badBars, bar) {
					p.Availability = 97
				}
				history = append(history, p)
			}
		}
		d.Bars7d = slo.DomainBars(history, keys, d.Target.Availability, f.at, 6*time.Hour, 28)
	}
	return page, nil
}

// fixtureSLO SLO 页与它最上面那一句：没达标的、慢的、照现在会用完的、请求太少的、只有探测的、什么都没有的（trouble），与都达标的
func fixtureSLO(t *testing.T, trouble bool) (*model.SLODomainsResponseV2, *model.Insight) {
	t.Helper()
	at := time.Date(2027, 2, 1, 3, 0, 0, 0, time.UTC)
	ok := func(host string) *model.ProbeItem {
		return fixtureProbe(host, model.ProbeStateOK, model.ProbeTagReachable, at, nil)
	}
	src := fixtureSLOSource{at: at, entries: []fixtureEntry{
		{host: "shop.example.com", backends: []slomodel.IngressSLO{fixtureBackend("web", 462240, 40, 211)}, recentRate: .5, badBars: []int{16}, probe: ok("shop.example.com")},
		{host: "api.example.com", backends: []slomodel.IngressSLO{fixtureBackend("catalog", 128400, 37, 180)}, recentRate: .4, probe: ok("api.example.com")},
		{host: "docs.example.com", backends: []slomodel.IngressSLO{fixtureBackend("docs", 20400, 0, 42)}, probe: ok("docs.example.com")},
	}}
	if trouble {
		src.entries[0].backends = []slomodel.IngressSLO{fixtureBackend("web", 462240, 2511, 690), fixtureBackend("checkout", 38110, 216, 540)}
		src.entries[0].recentRate, src.entries[0].badBars = 2, []int{25, 26, 27}
		src.entries[1].recentRate = 9
		src.entries[1].probe = fixtureProbe("api.example.com", model.ProbeStateOK, model.ProbeTagCertExpiring, at, func(it *model.ProbeItem) {
			it.Cert = &model.ProbeCert{NotAfter: at.AddDate(0, 0, 5).Format(time.RFC3339), DaysLeft: 5, Expiring: true}
		})
		src.entries = append(src.entries,
			fixtureEntry{host: "search.example.com", backends: []slomodel.IngressSLO{fixtureBackend("recommendation-engine-worker", 61200, 6, 1240)}, recentRate: .2, probe: ok("search.example.com")},
			fixtureEntry{host: "pay.example.com", backends: []slomodel.IngressSLO{fixtureBackend("payments", 41, 0, 96)}, probe: ok("pay.example.com")},
			fixtureEntry{host: "admin.example.com", probe: fixtureProbe("admin.example.com", model.ProbeStateUnverified, model.ProbeTagUnverified, at, func(it *model.ProbeItem) {
				it.Last.StatusCode = 404
				for i := range it.Bars {
					it.Bars[i].State = model.ProbeBarUnverified
				}
			})},
			fixtureEntry{host: "*.preview.example.com"},
		)
	}
	page, err := src.GetSLOPage(context.Background(), "c1", "1h", "")
	if err != nil {
		t.Fatal(err)
	}
	line, err := insight.NewInsightService(insight.Sources{SLO: src}).Build(context.Background(), insight.Request{Scope: phrases.ScopeSLO, ClusterID: "c1"})
	if err != nil {
		t.Fatal(err)
	}
	return page, line
}

func (f fixtureSLOSource) GetSLOEntryHistory(context.Context, string) (*slo.EntryHistory, error) {
	return nil, errors.New("都是 7 天以内的，不该来读更长的历史")
}

func TestWebFixtures_SLO(t *testing.T) {
	sloPage, sloLine := fixtureSLO(t, true)
	sloCalm, sloCalmLine := fixtureSLO(t, false)
	querytest.CheckWebFixtures(t, map[string]any{"slo-page": sloPage, "slo-line": sloLine, "slo-page-calm": sloCalm, "slo-line-calm": sloCalmLine})
}

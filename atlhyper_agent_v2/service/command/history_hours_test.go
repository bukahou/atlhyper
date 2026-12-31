package command

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/history"
	"AtlHyper/model_v3/slo"
)

type hoursOfTwoSites struct {
	repository.HistoryHoursRepository
	at time.Time
}

func (h hoursOfTwoSites) SiteHours(context.Context, command.HourRange) ([]slo.SLOHistoryPoint, error) {
	return []slo.SLOHistoryPoint{
		{Timestamp: h.at, ServiceKey: "shop/web", TotalRequests: 100, TotalErrors: 5, ClientErrors: 2, LatencyBuckets: []slo.LatencyBucket{{LE: 100, Count: 90}, {LE: 500, Count: 10}}},
		{Timestamp: h.at, ServiceKey: "shop/idle", TotalRequests: 60},
	}, nil
}

func (h hoursOfTwoSites) SiteCounts(context.Context, command.HourRange) ([]history.HourCount, error) {
	return []history.HourCount{{Hour: h.at.Unix(), Count: 240}}, nil
}

type routesOfTwoSites struct {
	repository.RouteRepository
	err error
}

func (r routesOfTwoSites) GetHostBackends(context.Context) (map[string][]string, error) {
	return map[string][]string{"www.example.com": {"shop/web"}, "shop.example.com": {"shop/web"}, "idle.example.com": {"shop/idle"}}, r.err
}

type probedHourly struct{ at time.Time }

func (p probedHourly) ResponsesInRange(context.Context, repository.ProbeRange, time.Duration) (map[repository.ProbeSlot]repository.ProbeResponses, error) {
	return map[repository.ProbeSlot]repository.ProbeResponses{
		{Host: "shop.example.com", At: p.at}: {Class2: 59, Class5: 1}, {Host: "idle.example.com", At: p.at}: {Class2: 60},
	}, nil
}

func (p probedHourly) DurationsInRange(context.Context, repository.ProbeRange, []float64, time.Duration) (map[repository.ProbeSlot]repository.ProbeDurations, error) {
	return nil, nil
}

// 按小时存的网址扣掉自己的探测、带上当时的域名；只有探测的那一个不出；路由读不到时不存没扣的
func TestSiteHoursWithoutProbes(t *testing.T) {
	at := time.Unix(7200, 0).UTC()
	p := command.HourStatsParams{Parts: []string{history.PartSiteCounts, history.PartSites}, Ranges: []command.HourRange{{From: at, To: at.Add(time.Hour)}}}
	s := &commandService{}
	WithHistoryHours(hoursOfTwoSites{at: at}, routesOfTwoSites{}, probedHourly{at})(s)
	got, err := s.metricHours(context.Background(), p)
	if err != nil {
		t.Fatal(err)
	}
	h := got.(*history.HourStats)
	if h.Scheme != history.Scheme || len(h.SiteCounts) != 1 || len(h.Sites) != 1 {
		t.Fatalf("%+v", h)
	}
	if one := h.Sites[0]; one.Requests != 40 || one.Errors != 4 || one.ClientErrors != 2 || len(one.Hosts) != 2 || one.Hosts[0] != "shop.example.com" || one.Latency == nil {
		t.Errorf("%+v", one)
	}
	WithHistoryHours(hoursOfTwoSites{at: at}, routesOfTwoSites{err: errors.New("读不到")}, probedHourly{at})(s)
	if _, err := s.metricHours(context.Background(), p); err == nil {
		t.Error("路由读不到时要算失败")
	}
}

package tools

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

type fakeSLORoutes []*model.SLORouteMapping

func (f fakeSLORoutes) GetSLORouteMappingsByDomain(context.Context, string, string) ([]*model.SLORouteMapping, error) {
	return f, nil
}

// 给了域名时另带 SLO 页入口详情已有的两项：状态码分布、5xx 来自哪个后端（与页面同一个合并函数）
func TestQuerySLO_StatusCodesAndBackends(t *testing.T) {
	ing := []slomodel.IngressSLO{
		{ServiceKey: "shop/web", DisplayName: "shop.example.com", TotalRequests: 100, ErrorRate: 6.5,
			StatusCodes: []slomodel.StatusCodeCount{{Code: "2xx", Count: 35}, {Code: "5xx", Count: 65}}},
		{ServiceKey: "shop/api", DisplayName: "shop.example.com", TotalRequests: 100,
			StatusCodes: []slomodel.StatusCodeCount{{Code: "2xx", Count: 100}}},
	}
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{SLOIngress: ing, SLOWindows: map[string]*slomodel.SLOWindowData{"24h": {Current: ing}}}}
	page := fixturePages{&questionFixture{slo: &model.SLODomainsResponseV2{Domains: []model.DomainSLOResponseV2{{Domain: "shop.example.com", Status: "critical"}}}}}
	out, err := querySLO(context.Background(), Deps{Snapshots: fakeSnaps{snap}, SLORoutes: fakeSLORoutes{}, SLOView: page}, "c1", querySLOParams{Domain: "shop.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Domains []struct {
			Domain      string                      `json:"domain"`
			Window      string                      `json:"statusCodesWindow"`
			StatusCodes []model.StatusCodeBreakdown `json:"statusCodes"`
			Backends    []model.SLOBackendErrors    `json:"errors5xxByBackend"`
		} `json:"domains"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v：%s", err, out)
	}
	if len(got.Domains) != 1 || got.Domains[0].Domain != "shop.example.com" {
		t.Fatalf("只给这个域名：%+v", got.Domains)
	}
	dom := got.Domains[0]
	if dom.Window != "24h" || len(dom.StatusCodes) != 2 || dom.StatusCodes[1].Code != "5xx" || dom.StatusCodes[1].Count != 65 {
		t.Errorf("这个域名合起来的状态码：%+v", dom)
	}
	if len(dom.Backends) != 2 || dom.Backends[0].Service != "web" || dom.Backends[0].SharePct != 100 || dom.Backends[0].Errors5xx != 65 {
		t.Errorf("5xx 按后端拆开：%+v", dom.Backends)
	}
}

// 给了域名时另带 5xx 按时间的分布（SLO 页入口详情同一个函数）：没给窗口时按这个入口的目标窗口（问「预算是哪段时间烧掉的」）；
// 格只列有 4xx / 5xx 的；没给域名时不带
func TestQuerySLO_ErrorsOverTime(t *testing.T) {
	bad := int64(574)
	f := &questionFixture{
		slo: &model.SLODomainsResponseV2{Domains: []model.DomainSLOResponseV2{{Domain: "shop.example.com", Status: "critical",
			Target: &model.SLOTargetSpec{Availability: 99, P95Latency: 300, WindowDays: 7}}}},
		sloErrors: &model.SLODomainErrorsResponse{Host: "shop.example.com", Window: "7d", StepSeconds: 21600, Collected: true, Total5xx: 574, Total4xx: 3,
			Buckets: []model.SLOErrorBucket{
				{From: "2026-12-03T12:00:00Z", To: "2026-12-03T18:00:00Z"},
				{From: "2026-12-03T18:00:00Z", To: "2026-12-04T00:00:00Z", Errors5xx: 574, Requests: 3000, SharePct: 100},
				{From: "2026-12-04T00:00:00Z", To: "2026-12-04T06:00:00Z", Errors4xx: 3, Requests: 900},
			},
			Peaks:    []model.SLOErrorBucket{{From: "2026-12-03T18:00:00Z", To: "2026-12-04T00:00:00Z", Errors5xx: 574, SharePct: 100}},
			Target:   model.SLOErrorsTarget{WindowDays: 7, Window: "7d", Bad: &bad, SameWindow: true},
			Backends: []model.SLOErrorBackend{{Namespace: "shop", Service: "web", Errors5xx: 574}},
		},
	}
	d := Deps{SLOView: fixturePages{f}}
	out, err := querySLO(context.Background(), d, "c1", querySLOParams{Domain: "shop.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Domains []struct {
			ErrorsOverTime *struct {
				Window   string                  `json:"window"`
				Total5xx int64                   `json:"total5xx"`
				Buckets  []model.SLOErrorBucket  `json:"buckets"`
				Peaks    []model.SLOErrorBucket  `json:"peaks"`
				Target   model.SLOErrorsTarget   `json:"target"`
				Backends []model.SLOErrorBackend `json:"backends"`
			} `json:"errorsOverTime"`
		} `json:"domains"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v：%s", err, out)
	}
	if len(got.Domains) != 1 || got.Domains[0].ErrorsOverTime == nil {
		t.Fatalf("给了域名要带 errorsOverTime：%s", out)
	}
	e := got.Domains[0].ErrorsOverTime
	if e.Window != "7d" || e.Total5xx != 574 || len(e.Buckets) != 2 || e.Buckets[0].Errors5xx != 574 || len(e.Peaks) != 1 || e.Target.Bad == nil || *e.Target.Bad != 574 || len(e.Backends) != 1 {
		t.Errorf("5xx 按时间的分布：%+v", e)
	}
	if len(f.sloErrorsAsked) != 1 || f.sloErrorsAsked[0] != "shop.example.com 7d" {
		t.Errorf("没给窗口时按目标窗口问：%v", f.sloErrorsAsked)
	}
	if _, err := querySLO(context.Background(), d, "c1", querySLOParams{Domain: "shop.example.com", Window: "24h"}); err != nil {
		t.Fatal(err)
	}
	if len(f.sloErrorsAsked) != 2 || f.sloErrorsAsked[1] != "shop.example.com 24h" {
		t.Errorf("给了窗口按它问：%v", f.sloErrorsAsked)
	}
	out, err = querySLO(context.Background(), d, "c1", querySLOParams{})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.sloErrorsAsked) != 2 || strings.Contains(out, "errorsOverTime") {
		t.Errorf("没给域名不带：%v", f.sloErrorsAsked)
	}
}

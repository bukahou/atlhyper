package tools

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

// 四个入口：shop/web 同时服务两个域名；另一个命名空间里也有叫 web 的服务；api 只有一个
func resolveFixture() (*questionFixture, Deps) {
	backend := func(ns, svc, route string) model.ServiceSLO {
		return model.ServiceSLO{ServiceKey: ns + "/" + svc, ServiceName: svc, Namespace: ns, IngressName: route, Status: "healthy"}
	}
	f := newQuestionFixture()
	f.slo = &model.SLODomainsResponseV2{Window: "24h", Domains: []model.DomainSLOResponseV2{
		{Domain: "shop.example.com", Status: "critical", Services: []model.ServiceSLO{backend("shop", "web", "shop-route")}},
		{Domain: "www.example.com", Status: "healthy", Services: []model.ServiceSLO{backend("shop", "web", "www-route")}},
		{Domain: "blog.example.com", Status: "healthy", Services: []model.ServiceSLO{backend("blog", "web", "blog-route")}},
		{Domain: "api.example.com", Status: "healthy", Services: []model.ServiceSLO{backend("shop", "api", "api-route")}},
	}}
	ing := []slomodel.IngressSLO{
		{ServiceKey: "shop/web", DisplayName: "shop.example.com", TotalRequests: 100,
			StatusCodes: []slomodel.StatusCodeCount{{Code: "2xx", Count: 67}, {Code: "5xx", Count: 33}}},
	}
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{SLOIngress: ing, SLOWindows: map[string]*slomodel.SLOWindowData{"24h": {Current: ing}}}}
	return f, Deps{SLOView: fixturePages{f}, Snapshots: fakeSnaps{snap}, SLORoutes: fakeSLORoutes{}}
}

type resolvedSLO struct {
	Domains []struct {
		Domain      string                      `json:"domain"`
		StatusCodes []model.StatusCodeBreakdown `json:"statusCodes"`
	} `json:"domains"`
	ResolvedFrom string `json:"resolvedFrom"`
	Ambiguous    bool   `json:"ambiguous"`
	Candidates   []struct {
		Domain  string `json:"domain"`
		Backend string `json:"backend"`
	} `json:"candidates"`
}

func runResolve(t *testing.T, d Deps, domain string) (resolvedSLO, error) {
	t.Helper()
	var got resolvedSLO
	out, err := querySLO(context.Background(), d, "c1", querySLOParams{Domain: domain})
	if err != nil {
		return got, err
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v：%s", err, out)
	}
	return got, nil
}

func domainsOf(r resolvedSLO) []string {
	out := []string{}
	for _, d := range r.Domains {
		out = append(out, d.Domain)
	}
	slices.Sort(out)
	return out
}

// 从事件主体的几种写法出发都找得到入口：命名空间/ingress/名字、命名空间/名字、只有名字（集群里唯一）；域名照旧
func TestQuerySLO_ResolvesSubjectForms(t *testing.T) {
	_, d := resolveFixture()
	cases := []struct {
		given string
		want  []string
	}{
		{"shop/ingress/web", []string{"shop.example.com", "www.example.com"}},
		{"shop/web", []string{"shop.example.com", "www.example.com"}},
		{"shop/ingress/shop-route", []string{"shop.example.com"}}, // 按路由对象的名字
		{"api", []string{"api.example.com"}},
		{"SHOP.example.com", []string{"shop.example.com"}},
	}
	for _, c := range cases {
		got, err := runResolve(t, d, c.given)
		if err != nil {
			t.Errorf("%s：%v", c.given, err)
			continue
		}
		if !slices.Equal(domainsOf(got), c.want) || got.Ambiguous {
			t.Errorf("%s：%v，want %v", c.given, domainsOf(got), c.want)
		}
		if c.given != "SHOP.example.com" && got.ResolvedFrom != c.given {
			t.Errorf("%s：结果写明是从哪个写法对上的：%q", c.given, got.ResolvedFrom)
		}
	}
}

// 只有名字、集群里不止一个：返回候选（每个候选写域名与后端），不给读数，也不算没查到
func TestQuerySLO_AmbiguousNameReturnsCandidates(t *testing.T) {
	_, d := resolveFixture()
	got, err := runResolve(t, d, "web")
	if err != nil {
		t.Fatalf("查到多个不是失败：%v", err)
	}
	if !got.Ambiguous || len(got.Domains) != 0 || len(got.Candidates) != 3 {
		t.Fatalf("候选：%+v", got)
	}
	backends := map[string]bool{}
	for _, c := range got.Candidates {
		backends[c.Backend] = true
		if c.Domain == "" {
			t.Errorf("候选要写域名：%+v", c)
		}
	}
	if !backends["shop/web"] || !backends["blog/web"] {
		t.Errorf("候选的后端：%v", backends)
	}
}

// 没查到是一种单独的结果（⛔ 不返回空列表让它看起来像「请求数为 0」）
func TestQuerySLO_UnknownIsNotFound(t *testing.T) {
	_, d := resolveFixture()
	for _, given := range []string{"nothing", "shop/ingress/nothing", "other/web"} {
		if _, err := runResolve(t, d, given); !errors.Is(err, toolkit.ErrNotFound) {
			t.Errorf("%s：%v", given, err)
		}
	}
}

// 状态码分布与 5xx 的时间分布按对上的域名取，⛔ 不拿给的写法当域名去查
func TestQuerySLO_StatusCodesUseResolvedDomain(t *testing.T) {
	f, d := resolveFixture()
	got, err := runResolve(t, d, "shop/ingress/web")
	if err != nil {
		t.Fatal(err)
	}
	var shop []model.StatusCodeBreakdown
	for _, dom := range got.Domains {
		if dom.Domain == "shop.example.com" {
			shop = dom.StatusCodes
		}
	}
	if len(shop) != 2 || shop[1].Code != "5xx" || shop[1].Count != 33 {
		t.Errorf("shop.example.com 的状态码：%+v", shop)
	}
	for _, asked := range f.sloErrorsAsked {
		if asked != "shop.example.com 24h" && asked != "www.example.com 24h" {
			t.Errorf("5xx 的时间分布按域名问：%v", f.sloErrorsAsked)
		}
	}
}

// query_routing 给的 host 不是集群里的域名：查不到（写明 host 要写域名、按服务查给 namespace + name），⛔ 不返回空列表
func TestQueryRouting_UnknownHostIsNotFound(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Routes: cluster.HostRoutesFrom(map[string][]string{"shop.example.com": {"shop/web"}})}
	reg := toolkit.NewRegistry()
	reg.Register(serviceTools(Deps{Snapshots: fakeSnaps{snap}})...)
	if _, err := execTool(context.Background(), reg, "c1", allowAll, "query_routing", `{"host":"web"}`); !errors.Is(err, toolkit.ErrNotFound) {
		t.Errorf("不是域名：%v", err)
	}
	out, err := execTool(context.Background(), reg, "c1", allowAll, "query_routing", `{"host":"shop.example.com"}`)
	if err != nil || !json.Valid([]byte(out)) {
		t.Errorf("域名照旧：%v %s", err, out)
	}
}

package sloview

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/slo"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

// multiBackendSource 一个域名按路径转到几个后端（每个后端一条路由映射）
type multiBackendSource struct {
	*fakeSource
	domain   string
	backends []string
}

func (m multiBackendSource) GetSLOAllDomains(context.Context, string) ([]string, error) {
	return []string{m.domain}, nil
}

func (m multiBackendSource) GetSLORouteMappingsByDomain(_ context.Context, _ string, domain string) ([]*model.SLORouteMapping, error) {
	if domain != m.domain {
		return nil, nil
	}
	out := make([]*model.SLORouteMapping, 0, len(m.backends))
	for i, key := range m.backends {
		out = append(out, &model.SLORouteMapping{Domain: domain, PathPrefix: "/p" + string(rune('a'+i)), ServiceKey: key, ServiceName: key, Namespace: "shop"})
	}
	return out, nil
}

func burnOf(t *testing.T, b *model.SLOBudget, window string) (slo.BurnRateWindow, bool) {
	t.Helper()
	if b == nil {
		return slo.BurnRateWindow{}, false
	}
	for _, r := range b.BurnRates {
		if r.Window == window {
			return r, true
		}
	}
	return slo.BurnRateWindow{}, false
}

// twoBackendDomain 目标 99% / 7 天：七天里大后端 90,000 / 0、小后端 10,000 / 200；最近一小时大后端 800 / 0、小后端 200 / 200
func twoBackendDomain() multiBackendSource {
	snap := &cluster.OTelSnapshot{SLOWindows: map[string]*slomodel.SLOWindowData{
		"1h": {Current: []slomodel.IngressSLO{ingressOf("shop/gateway", 800, 0, 50), ingressOf("shop/checkout", 200, 200, 50)}},
		"3d": {Current: []slomodel.IngressSLO{ingressOf("shop/gateway", 40000, 0, 50), ingressOf("shop/checkout", 4000, 200, 50)}},
		"7d": {Current: []slomodel.IngressSLO{ingressOf("shop/gateway", 90000, 0, 50), ingressOf("shop/checkout", 10000, 200, 50)}},
	}}
	return multiBackendSource{fakeSource: &fakeSource{otel: snap}, domain: "shop.example.com", backends: []string{"shop/gateway", "shop/checkout"}}
}

// 一个域名转到几个后端：各档燃烧率按同一窗口里几个后端合起来的请求算（1 小时 200 / 1,000 = 20%，目标 99% ⇒ 20 倍），
// 不再只看目标窗口里请求最多的那个后端（它一个错都没有，会得 0）
func TestDomainBurnRate_MergesBackendsInWindow(t *testing.T) {
	resp, err := Domains(context.Background(), twoBackendDomain(), "c1", "24h", Environments{})
	if err != nil {
		t.Fatal(err)
	}
	d := domainOf(t, resp, "shop.example.com")
	if d.Status != statusCritical {
		t.Fatalf("入口状态取后端里最差的：%s", d.Status)
	}
	r, ok := burnOf(t, d.Budget, "1h")
	if !ok || r.Rate != 20 || r.Status != "crit" {
		t.Fatalf("一小时燃烧率：%+v（有 %v），want 20 / crit", r, ok)
	}
	// 3 天：200 / 44,000 ≈ 0.4545% ⇒ 0.45 倍；没在烧，不给多久用完
	if r, ok := burnOf(t, d.Budget, "3d"); !ok || r.Rate != 0.45 {
		t.Fatalf("三天燃烧率：%+v（有 %v）", r, ok)
	}
	if d.Budget.ExhaustHours != nil {
		t.Fatalf("三天燃烧率不到 1，不给多久用完：%v", *d.Budget.ExhaustHours)
	}
	// 预算仍按目标窗口合起来的数：允许 1,000，已错 200
	if d.Budget.AllowedEvents != 1000 || d.Budget.ConsumedEvents != 200 {
		t.Fatalf("预算：%+v", d.Budget)
	}
	// 快照里没有的一档不出现（不拿 0 顶）
	if _, ok := burnOf(t, d.Budget, "6h"); ok {
		t.Fatal("6h 这一轮没采到，不该出现")
	}
}

// 大小两个后端对调（请求多的那个在出错）：结果一样，与哪个后端请求多无关
func TestDomainBurnRate_SameWhenBackendsSwap(t *testing.T) {
	src := twoBackendDomain()
	src.backends = []string{"shop/checkout", "shop/gateway"}
	resp, err := Domains(context.Background(), src, "c1", "24h", Environments{})
	if err != nil {
		t.Fatal(err)
	}
	if r, ok := burnOf(t, domainOf(t, resp, "shop.example.com").Budget, "1h"); !ok || r.Rate != 20 {
		t.Fatalf("一小时燃烧率：%+v", r)
	}
}

// 某个后端这一档没有出现（这段时间没有请求）：按出现的后端合起来算；这一档谁都没出现时不给
func TestDomainBurnRate_BackendAbsentInWindow(t *testing.T) {
	src := twoBackendDomain()
	src.otel.SLOWindows["1h"] = &slomodel.SLOWindowData{Current: []slomodel.IngressSLO{ingressOf("shop/checkout", 50, 5, 50)}}
	src.otel.SLOWindows["6h"] = &slomodel.SLOWindowData{Current: []slomodel.IngressSLO{ingressOf("other/web", 50, 5, 50)}}
	resp, err := Domains(context.Background(), src, "c1", "24h", Environments{})
	if err != nil {
		t.Fatal(err)
	}
	b := domainOf(t, resp, "shop.example.com").Budget
	if r, ok := burnOf(t, b, "1h"); !ok || r.Rate != 10 {
		t.Fatalf("一小时只有小后端 50 / 5：%+v", r)
	}
	if r, ok := burnOf(t, b, "6h"); ok {
		t.Fatalf("6h 这个入口的后端都没出现，不给：%+v", r)
	}
}

// 阳性对照：只有一个后端的入口，入口的燃烧率与这个后端自己的、与按 Agent 给的次数算出来的一样
func TestDomainBurnRate_SingleBackendUnchanged(t *testing.T) {
	resp, err := Domains(context.Background(), devLikeSource(), "c1", "24h", Environments{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		host, key string
	}{{"burning.example.com", "burning/web"}, {"busy.example.com", "busy/web"}, {"burnt.example.com", "burnt/web"}} {
		d := domainOf(t, resp, c.host)
		if len(d.Services) != 1 || d.Budget == nil || d.Services[0].Budget == nil {
			t.Fatalf("%s：%+v", c.host, d)
		}
		for _, w := range slo.BurnRateWindows {
			dr, dok := burnOf(t, d.Budget, w)
			sr, sok := burnOf(t, d.Services[0].Budget, w)
			if dok != sok || dr != sr {
				t.Errorf("%s %s：入口 %+v，后端 %+v", c.host, w, dr, sr)
			}
			var agent *slomodel.IngressSLO
			for _, ing := range devLikeSource().otel.SLOWindows[w].Current {
				if ing.ServiceKey == c.key {
					agent = &ing
				}
			}
			if want := slo.BuildBurnRateWindow(w, agent.TotalRequests, agent.TotalErrors, 99); dr != want {
				t.Errorf("%s %s：%+v，按 Agent 的次数 %+v", c.host, w, dr, want)
			}
		}
	}
	// burning：3 天错误率 2% ⇒ 2 倍，七天还剩一半 ⇒ 42 小时用完（与改之前同一个数）
	d := domainOf(t, resp, "burning.example.com")
	if d.Budget.ExhaustHours == nil || *d.Budget.ExhaustHours != 42 {
		t.Fatalf("多久用完：%v", d.Budget.ExhaustHours)
	}
}

package tools

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/service/query/sloview"
	"AtlHyper/atlhyper_master_v2/slo"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

// twoBackendSLO 一个域名按路径转到两个后端的 SLO 页数据源（目标用默认的 99% / 7 天）
type twoBackendSLO struct{ otel *cluster.OTelSnapshot }

func (s twoBackendSLO) GetOTelSnapshot(context.Context, string) (*cluster.OTelSnapshot, error) {
	return s.otel, nil
}
func (twoBackendSLO) GetOTelTimeline(context.Context, string, time.Time) ([]cluster.OTelEntry, error) {
	return nil, nil
}
func (twoBackendSLO) GetSLOAllDomains(context.Context, string) ([]string, error) {
	return []string{"shop.example.com"}, nil
}
func (twoBackendSLO) GetSLORouteMappingByServiceKey(context.Context, string, string) (*model.SLORouteMapping, error) {
	return nil, nil
}
func (twoBackendSLO) GetSLORouteMappingsByDomain(context.Context, string, string) ([]*model.SLORouteMapping, error) {
	return []*model.SLORouteMapping{
		{Domain: "shop.example.com", PathPrefix: "/", ServiceKey: "shop/gateway", ServiceName: "gateway", Namespace: "shop"},
		{Domain: "shop.example.com", PathPrefix: "/pay", ServiceKey: "shop/checkout", ServiceName: "checkout", Namespace: "shop"},
	}, nil
}
func (twoBackendSLO) GetSLOTargets(context.Context, string) ([]model.SLOTargetResponse, error) {
	return nil, nil
}

// realSLOPage 工具读的就是 SLO 页的同一个函数
type realSLOPage struct{ src sloview.Source }

func (p realSLOPage) GetSLODomains(ctx context.Context, clusterID, window string) (*model.SLODomainsResponseV2, error) {
	return sloview.Domains(ctx, p.src, clusterID, window)
}
func (realSLOPage) GetSLODomainErrors(context.Context, string, string, string) (*model.SLODomainErrorsResponse, error) {
	return nil, nil
}

func sloIngressOf(key string, total, bad int64) slomodel.IngressSLO {
	return slomodel.IngressSLO{ServiceKey: key, TotalRequests: total, TotalErrors: bad, ErrorRate: float64(bad) / float64(total) * 100}
}

// 多后端的入口：工具给的一小时燃烧率与 SLO 页同一个数——两个后端合起来 200 / 1,000 = 20%，目标 99% ⇒ 20 倍、crit
func TestQuerySLO_MultiBackendBurnRateMatchesPage(t *testing.T) {
	src := twoBackendSLO{otel: &cluster.OTelSnapshot{SLOWindows: map[string]*slomodel.SLOWindowData{
		"1h": {Current: []slomodel.IngressSLO{sloIngressOf("shop/gateway", 800, 0), sloIngressOf("shop/checkout", 200, 200)}},
		"7d": {Current: []slomodel.IngressSLO{sloIngressOf("shop/gateway", 90000, 0), sloIngressOf("shop/checkout", 10000, 200)}},
	}}}
	page, err := sloview.Domains(context.Background(), src, "c1", "24h")
	if err != nil || len(page.Domains) != 1 || page.Domains[0].Budget == nil {
		t.Fatalf("页面：%v %+v", err, page)
	}
	var pageRate *slo.BurnRateWindow
	for i, r := range page.Domains[0].Budget.BurnRates {
		if r.Window == "1h" {
			pageRate = &page.Domains[0].Budget.BurnRates[i]
		}
	}

	out, err := querySLO(context.Background(), Deps{SLOView: realSLOPage{src}}, "c1", querySLOParams{Domain: "shop.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Domains []struct {
			Status string `json:"status"`
			Budget struct {
				BurnRates []slo.BurnRateWindow `json:"burnRates"`
			} `json:"budget"`
		} `json:"domains"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got.Domains) != 1 {
		t.Fatalf("%v：%s", err, out)
	}
	var toolRate *slo.BurnRateWindow
	for i, r := range got.Domains[0].Budget.BurnRates {
		if r.Window == "1h" {
			toolRate = &got.Domains[0].Budget.BurnRates[i]
		}
	}
	if pageRate == nil || toolRate == nil || *pageRate != *toolRate {
		t.Fatalf("页面 %+v，工具 %+v", pageRate, toolRate)
	}
	if toolRate.Rate != 20 || toolRate.Status != "crit" || got.Domains[0].Status != "critical" {
		t.Fatalf("一小时燃烧率 %+v，入口 %s", toolRate, got.Domains[0].Status)
	}
}

package tools

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/slo"
	"AtlHyper/atlhyper_master_v2/service/query/sloview"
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

func (p realSLOPage) GetSLODomains(ctx context.Context, clusterID, window, _ string) (*model.SLODomainsResponseV2, error) {
	return sloview.Domains(ctx, p.src, clusterID, window, sloview.Environments{})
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
	page, err := sloview.Domains(context.Background(), src, "c1", "24h", sloview.Environments{})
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

// 出错的后端这一小时一样本都没有（新版 Agent 带了样本情况）：工具照页面的数给一小时 0 倍、good，
// 同时在 backendCoverage 里写明「纳入 1 个、应有 2 个、shop/checkout 没采到」，口径是「已观测的后端」
func TestQuerySLO_BackendCoverageWhenBackendMissing(t *testing.T) {
	cov := func() *slomodel.SLOWindowCoverage { return &slomodel.SLOWindowCoverage{IdleBackends: []string{}} }
	src := twoBackendSLO{otel: &cluster.OTelSnapshot{SLOWindows: map[string]*slomodel.SLOWindowData{
		"1h": {Current: []slomodel.IngressSLO{sloIngressOf("shop/gateway", 800, 0)}, Coverage: cov()},
		"7d": {Current: []slomodel.IngressSLO{sloIngressOf("shop/gateway", 90000, 0), sloIngressOf("shop/checkout", 10000, 200)}, Coverage: cov()},
	}}}
	out, err := querySLO(context.Background(), Deps{SLOView: realSLOPage{src}}, "c1", querySLOParams{Domain: "shop.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Domains []struct {
			Budget struct {
				BurnRates []slo.BurnRateWindow `json:"burnRates"`
			} `json:"budget"`
			BackendCoverage struct {
				InTargetWindow *model.SLOBackendCoverage  `json:"inTargetWindow"`
				BurnRates      []model.SLOBackendCoverage `json:"burnRates"`
			} `json:"backendCoverage"`
		} `json:"domains"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil || len(got.Domains) != 1 {
		t.Fatalf("%v：%s", err, out)
	}
	d := got.Domains[0]
	if len(d.Budget.BurnRates) == 0 || d.Budget.BurnRates[0].Window != "1h" || d.Budget.BurnRates[0].Rate != 0 || d.Budget.BurnRates[0].Status != "good" {
		t.Fatalf("燃烧率与页面一样按剩下的后端算：%+v", d.Budget.BurnRates)
	}
	c := d.BackendCoverage.BurnRates
	if len(c) != 1 || c[0].Window != "1h" || c[0].Included != 1 || c[0].Expected != 2 || c[0].Basis != model.SLOBasisObservedBackends ||
		len(c[0].Missing) != 1 || c[0].Missing[0].ServiceKey != "shop/checkout" || c[0].Missing[0].Reason != model.SLOBackendNoSamples {
		t.Fatalf("各档燃烧率的后端纳入情况：%+v", c)
	}
	if t7 := d.BackendCoverage.InTargetWindow; t7 == nil || t7.Included != 2 || t7.Basis != model.SLOBasisAllBackends {
		t.Fatalf("目标窗口两个后端都在：%+v", t7)
	}
}

func (twoBackendSLO) GetSLOEntryHistory(context.Context, string) (*slo.EntryHistory, error) {
	return nil, errors.New("都是 7 天以内的，不该来读更长的历史")
}

// SLODomainDistribution 与查询层同一个函数
func (realSLOPage) SLODomainDistribution(domain string, source, windowed, recent []slomodel.IngressSLO, mappings []*model.SLORouteMapping) model.LatencyDistributionResponse {
	return sloview.DomainDistribution(domain, source, windowed, recent, mappings)
}

func (p realSLOPage) GetSLODomainLatency(ctx context.Context, clusterID, host, window string) (*model.LatencyDistributionResponse, error) {
	return sloview.Latency(ctx, p.src, clusterID, host, window, nil)
}

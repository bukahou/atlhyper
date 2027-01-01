package sloview

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/slo"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

// fakeSource 没有路由映射（dev 的实际情况）：入口列表走「按服务键分组」的退路
type fakeSource struct {
	otel    *cluster.OTelSnapshot
	targets []model.SLOTargetResponse
}

func (f *fakeSource) GetOTelSnapshot(context.Context, string) (*cluster.OTelSnapshot, error) {
	return f.otel, nil
}
func (f *fakeSource) GetOTelTimeline(context.Context, string, time.Time) ([]cluster.OTelEntry, error) {
	return nil, nil
}
func (f *fakeSource) GetSLOAllDomains(context.Context, string) ([]string, error) { return nil, nil }
func (f *fakeSource) GetSLORouteMappingByServiceKey(context.Context, string, string) (*model.SLORouteMapping, error) {
	return nil, nil
}
func (f *fakeSource) GetSLORouteMappingsByDomain(context.Context, string, string) ([]*model.SLORouteMapping, error) {
	return nil, nil
}
func (f *fakeSource) GetSLOTargets(context.Context, string) ([]model.SLOTargetResponse, error) {
	return f.targets, nil
}

func fallbackSource() *fakeSource {
	ingress := []slomodel.IngressSLO{
		{ServiceKey: "shop/web", DisplayName: "shop.example.com", TotalRequests: 1000, TotalErrors: 0, SuccessRate: 100, P95Ms: 350},
		{ServiceKey: "quiet/web", DisplayName: "quiet.example.com", TotalRequests: 0},
	}
	return &fakeSource{
		// 查看窗口（24h）与目标窗口（7d）用同一份数
		otel: &cluster.OTelSnapshot{SLOIngress: ingress, SLOWindows: map[string]*slomodel.SLOWindowData{
			"24h": {Current: ingress}, "7d": {Current: ingress},
		}},
		// 目标按域名存（改目标弹窗传的是页面上的域名）
		targets: []model.SLOTargetResponse{{Host: "shop.example.com", AvailabilityTarget: 99.5, P95LatencyTarget: 400, WindowDays: 7}},
	}
}

func domainOf(t *testing.T, resp *model.SLODomainsResponseV2, host string) model.DomainSLOResponseV2 {
	t.Helper()
	for _, d := range resp.Domains {
		if d.Domain == host {
			return d
		}
	}
	t.Fatalf("没有 %s：%+v", host, resp.Domains)
	return model.DomainSLOResponseV2{}
}

// 没有路由映射时也按域名取目标：改过的目标要在入口列表里生效
func TestDomains_FallbackUsesTargetByDomain(t *testing.T) {
	resp, err := Domains(context.Background(), fallbackSource(), "c1", slomodel.DefaultWindow, Environments{})
	if err != nil {
		t.Fatal(err)
	}
	shop := domainOf(t, resp, "shop.example.com")
	if shop.Target == nil || shop.Target.P95Latency != 400 || shop.Target.Availability != 99.5 {
		t.Errorf("取到的目标：%+v", shop.Target)
	}
	if shop.Status != statusHealthy {
		t.Errorf("P95 350 毫秒在目标 400 以内，应达标：%s", shop.Status)
	}
}

// 没有请求的入口：没有现状数据（不是可用性 0%）、没有预算（不是 100%），不进汇总的平均、预算最紧与最慢
func TestDomains_NoRequestsNotCounted(t *testing.T) {
	resp, err := Domains(context.Background(), fallbackSource(), "c1", slomodel.DefaultWindow, Environments{})
	if err != nil {
		t.Fatal(err)
	}
	quiet := domainOf(t, resp, "quiet.example.com")
	if quiet.Summary != nil || quiet.TargetSummary != nil || quiet.ErrorBudgetRemaining != nil || quiet.Status != statusUnknown {
		t.Errorf("没有请求的入口：summary=%+v budget=%v status=%s", quiet.Summary, quiet.ErrorBudgetRemaining, quiet.Status)
	}
	if resp.Summary.AvgAvailability == nil || *resp.Summary.AvgAvailability != 100 {
		t.Errorf("平均可用性只算有请求的入口：%v", resp.Summary.AvgAvailability)
	}
	if b := resp.Summary.TightestBudget; b == nil || b.Host != "shop.example.com" {
		t.Errorf("预算最紧的不是没有数据的入口：%+v", b)
	}
}

// mappedSource 有路由映射：入口下面挂着后端服务
type mappedSource struct{ *fakeSource }

func (m mappedSource) GetSLOAllDomains(context.Context, string) ([]string, error) {
	return []string{"shop.example.com"}, nil
}
func (m mappedSource) GetSLORouteMappingsByDomain(context.Context, string, string) ([]*model.SLORouteMapping, error) {
	return []*model.SLORouteMapping{{Domain: "shop.example.com", PathPrefix: "/", ServiceKey: "shop/web", ServiceName: "web", Namespace: "shop"}}, nil
}

// 有路由映射时，入口下每个服务的达标判断也按这个域名的目标（目标按域名存，不按服务键）
func TestDomains_MappedServicesUseDomainTarget(t *testing.T) {
	resp, err := Domains(context.Background(), mappedSource{fallbackSource()}, "c1", slomodel.DefaultWindow, Environments{})
	if err != nil {
		t.Fatal(err)
	}
	shop := domainOf(t, resp, "shop.example.com")
	if len(shop.Services) != 1 {
		t.Fatalf("服务：%+v", shop.Services)
	}
	svc := shop.Services[0]
	if svc.Target == nil || svc.Target.P95Latency != 400 {
		t.Errorf("服务应用域名的目标：%+v", svc.Target)
	}
	if svc.Status != statusHealthy || shop.Status != statusHealthy {
		t.Errorf("P95 350 毫秒在目标 400 以内，服务与入口都应达标：%s / %s", svc.Status, shop.Status)
	}
}

// 只看一组环境：列表与汇总都只算这一组的；每个入口写明是哪一组
func TestDomains_OnlyOneEnvironment(t *testing.T) {
	envs := Environments{Only: "dev", Of: func(d model.DomainSLOResponseV2) string {
		if d.Domain == "quiet.example.com" {
			return "production"
		}
		return "dev"
	}}
	resp, err := Domains(context.Background(), fallbackSource(), "c1", slomodel.DefaultWindow, envs)
	if err != nil {
		t.Fatal(err)
	}
	if len(resp.Domains) != 1 || resp.Domains[0].EnvGroup != "dev" || resp.Summary.TotalDomains != 1 || resp.Summary.TotalServices != 1 {
		t.Errorf("只看 dev：%d 个入口，汇总 %+v", len(resp.Domains), resp.Summary)
	}
}

func (f *fakeSource) GetSLOEntryHistory(context.Context, string) (*slo.EntryHistory, error) {
	return nil, errors.New("这份数据用不到 30 天、90 天，不该来读")
}

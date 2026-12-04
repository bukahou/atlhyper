package tools

import (
	"context"
	"encoding/json"
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
	slomodel "AtlHyper/model_v3/slo"
)

type fakeSLORoutes []*model.SLORouteMapping

func (f fakeSLORoutes) GetSLORouteMappingsByDomain(context.Context, string, string) ([]*model.SLORouteMapping, error) {
	return f, nil
}

// 入口 SLO 的结果带上 SLO 页已有的两项：状态码分布、出错的请求来自哪个后端（与页面同一个合并函数）
func TestQuerySLO_StatusCodesAndBackends(t *testing.T) {
	ing := []slomodel.IngressSLO{
		{ServiceKey: "shop/web", DisplayName: "shop.example.com", TotalRequests: 100, ErrorRate: 6.5,
			StatusCodes: []slomodel.StatusCodeCount{{Code: "2xx", Count: 35}, {Code: "5xx", Count: 65}}},
		{ServiceKey: "shop/api", DisplayName: "shop.example.com", TotalRequests: 100,
			StatusCodes: []slomodel.StatusCodeCount{{Code: "2xx", Count: 100}}},
	}
	snap := &cluster.ClusterSnapshot{OTel: &cluster.OTelSnapshot{SLOIngress: ing, SLOWindows: map[string]*slomodel.SLOWindowData{"24h": {Current: ing}}}}
	out, err := querySLO(context.Background(), Deps{Snapshots: fakeSnaps{snap}, SLORoutes: fakeSLORoutes{}}, "c1", querySLOParams{Domain: "shop.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Services []struct {
			Service     string                     `json:"service"`
			StatusCodes []slomodel.StatusCodeCount `json:"statusCodes"`
		} `json:"services"`
		StatusCodes []model.StatusCodeBreakdown `json:"statusCodes"`
		Backends    []model.SLOBackendErrors    `json:"backends"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v：%s", err, out)
	}
	if len(got.Services) != 2 || len(got.Services[0].StatusCodes) == 0 {
		t.Errorf("每个后端带状态码：%+v", got.Services)
	}
	if len(got.StatusCodes) != 2 || got.StatusCodes[1].Code != "5xx" || got.StatusCodes[1].Count != 65 {
		t.Errorf("这个域名合起来的状态码：%+v", got.StatusCodes)
	}
	if len(got.Backends) != 2 || got.Backends[0].Service != "web" || got.Backends[0].SharePct != 100 || got.Backends[0].Errors5xx != 65 {
		t.Errorf("5xx 按后端拆开：%+v", got.Backends)
	}
}

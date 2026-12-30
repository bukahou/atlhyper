package convert

import (
	"testing"

	"AtlHyper/model_v3/apm"
)

// 链路页按环境筛：只在这个环境的服务里取；环境的选项按全部服务给（选了一个之后别的选项还在）；
// 同名服务两个环境时下拉里只出现一次。不选环境时与以前一样（阳性对照）
func TestTraceOverview_Env(t *testing.T) {
	services := []apm.APMService{
		{Name: "library", Namespace: "shop", Environment: "prod", SpanCount: 900, SuccessRate: 1, P95Ms: 100},
		{Name: "library", Namespace: "shop-dev", Environment: "dev", SpanCount: 40, SuccessRate: 0.5, P95Ms: 300},
		{Name: "gateway", Namespace: "shop", Environment: "prod", SpanCount: 500, SuccessRate: 1, P95Ms: 50},
	}
	all := TraceOverview(nil, services, nil, "library", apm.ServiceScope{})
	if all.Requests != 900 || all.Environment != "prod" || len(all.Services) != 2 || all.Services[0] != "library" {
		t.Errorf("不选环境：取请求最多的那一行，名字不重复：%+v", all)
	}
	if len(all.Environments) != 2 || all.Environments[0].Name != "prod" || all.Environments[0].Count != 2 {
		t.Errorf("环境的选项：%+v", all.Environments)
	}
	dev := "dev"
	got := TraceOverview(nil, services, nil, "library", apm.ServiceScope{Env: &dev})
	if got == nil || got.Requests != 40 || got.Namespace != "shop-dev" || got.Environment != "dev" || got.ErrorPct != 50 {
		t.Fatalf("选 dev：只算 dev 那一行：%+v", got)
	}
	if len(got.Services) != 1 || got.Services[0] != "library" || len(got.Environments) != 2 {
		t.Errorf("选 dev：下拉只有 dev 的服务，环境选项不变：%+v", got)
	}
	if TraceOverview(nil, services, nil, "gateway", apm.ServiceScope{Env: &dev}) != nil {
		t.Error("这个环境里没有这个服务：nil")
	}
	if def := TraceOverview(nil, services, nil, "", apm.ServiceScope{Env: &dev}); def.Service != "library" || def.Environment != "dev" {
		t.Errorf("选 dev、没选服务：取 dev 里请求最多的：%+v", def)
	}
	none := ""
	if empty := TraceOverview(nil, services, nil, "", apm.ServiceScope{Env: &none}); empty == nil || empty.Service != "" || len(empty.Services) != 0 || len(empty.Environments) != 2 {
		t.Errorf("这个环境一个服务都没有：空的汇总，环境选项照给：%+v", empty)
	}
}

func TestTraceOverview_EnvGroup(t *testing.T) {
	services := []apm.APMService{
		{Name: "bots", Namespace: "bots", SpanCount: 10, SuccessRate: 1}, {Name: "library", Namespace: "shop", Environment: "prod", SpanCount: 900, SuccessRate: 1},
		{Name: "library", Namespace: "shop-dev", Environment: "dev", SpanCount: 4000, SuccessRate: 1},
	}
	got := TraceOverview(nil, services, nil, "", apm.ServiceScope{EnvGroup: apm.EnvGroupProduction})
	if got.Service != "library" || got.Requests != 900 || len(got.Services) != 2 {
		t.Errorf("正式：%+v，want library 与没写环境的 bots", got)
	}
}

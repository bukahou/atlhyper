package sloview

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	slomodel "AtlHyper/model_v3/slo"
)

func coverageOf(t *testing.T, list []model.SLOBackendCoverage, window string) *model.SLOBackendCoverage {
	t.Helper()
	for i := range list {
		if list[i].Window == window {
			return &list[i]
		}
	}
	return nil
}

// withAgentCoverage 新版 Agent：每档都带样本情况（idle 是这一档有样本、请求数没增加的后端）
func withAgentCoverage(src multiBackendSource, idle map[string][]string) multiBackendSource {
	for w, data := range src.otel.SLOWindows {
		data.Coverage = &slomodel.SLOWindowCoverage{IdleBackends: append([]string{}, idle[w]...)}
	}
	return src
}

// 两个后端、出错的那个这一小时一行都没有（一个样本都没有）：一小时燃烧率照旧按剩下的后端算（0 倍、good），
// 同时写明「纳入 1 个、应有 2 个，shop/checkout 没采到」，读数口径是「已观测的后端」
func TestBackendCoverage_MissingBackendNoSamples(t *testing.T) {
	src := withAgentCoverage(twoBackendDomain(), nil)
	src.otel.SLOWindows["1h"].Current = []slomodel.IngressSLO{ingressOf("shop/gateway", 800, 0, 50)}
	resp, err := Domains(context.Background(), src, "c1", "1h", Environments{})
	if err != nil {
		t.Fatal(err)
	}
	d := domainOf(t, resp, "shop.example.com")
	if r, ok := burnOf(t, d.Budget, "1h"); !ok || r.Rate != 0 || r.Status != "good" {
		t.Fatalf("计算规则不变：一小时按剩下的后端算 %+v", r)
	}
	c := coverageOf(t, d.BurnCoverage, "1h")
	if c == nil || c.Included != 1 || c.Expected != 2 || c.Basis != model.SLOBasisObservedBackends ||
		len(c.Missing) != 1 || c.Missing[0].ServiceKey != "shop/checkout" || c.Missing[0].Reason != model.SLOBackendNoSamples {
		t.Fatalf("一小时的后端纳入情况：%+v", c)
	}
	named := false // 缺的后端带上它是哪个服务（与背后服务那一行同一个名字），页面按它写名字
	for _, s := range d.Services {
		named = named || (s.ServiceKey == c.Missing[0].ServiceKey && s.ServiceName != "" && s.Namespace == c.Missing[0].Namespace && s.ServiceName == c.Missing[0].ServiceName)
	}
	if !named {
		t.Fatalf("缺的后端没有带上名字：%+v，背后的服务 %+v", c.Missing[0], d.Services)
	}
	if d.Coverage == nil || d.Coverage.Window != "1h" || d.Coverage.Basis != model.SLOBasisObservedBackends {
		t.Fatalf("查看窗口（1h）的读数同样写明：%+v", d.Coverage)
	}
	// 目标窗口（7 天）两个后端都在：没有缺的说法
	if d.TargetCoverage == nil || d.TargetCoverage.Window != "7d" || d.TargetCoverage.Included != 2 || len(d.TargetCoverage.Missing) != 0 ||
		d.TargetCoverage.Basis != model.SLOBasisAllBackends {
		t.Fatalf("目标窗口：%+v", d.TargetCoverage)
	}
}

// 阳性对照：两个后端都有行时没有缺的说法
func TestBackendCoverage_AllBackendsPresent(t *testing.T) {
	resp, err := Domains(context.Background(), withAgentCoverage(twoBackendDomain(), nil), "c1", "1h", Environments{})
	if err != nil {
		t.Fatal(err)
	}
	d := domainOf(t, resp, "shop.example.com")
	for _, w := range []string{"1h", "3d", "7d"} {
		c := coverageOf(t, d.BurnCoverage, w)
		if w == "7d" {
			c = d.TargetCoverage
		}
		if c == nil || c.Included != 2 || c.Expected != 2 || len(c.Missing) != 0 || c.Basis != model.SLOBasisAllBackends || c.Unattributed != 0 {
			t.Errorf("%s：%+v", w, c)
		}
	}
	if r, ok := burnOf(t, d.Budget, "1h"); !ok || r.Rate != 20 {
		t.Fatalf("一小时燃烧率：%+v", r)
	}
}

// 有样本、请求数没增加（零流量）：缺的原因写零流量，读数就是整个入口的（口径不降为「已观测的后端」）
func TestBackendCoverage_ZeroTrafficIsComplete(t *testing.T) {
	src := withAgentCoverage(twoBackendDomain(), map[string][]string{"1h": {"shop/checkout"}})
	src.otel.SLOWindows["1h"].Current = []slomodel.IngressSLO{ingressOf("shop/gateway", 800, 0, 50)}
	resp, err := Domains(context.Background(), src, "c1", "1h", Environments{})
	if err != nil {
		t.Fatal(err)
	}
	c := coverageOf(t, domainOf(t, resp, "shop.example.com").BurnCoverage, "1h")
	if c == nil || c.Included != 1 || c.Expected != 2 || c.Basis != model.SLOBasisAllBackends ||
		len(c.Missing) != 1 || c.Missing[0].Reason != model.SLOBackendZeroTraffic {
		t.Fatalf("零流量：%+v", c)
	}
}

// 旧版 Agent（不带样本情况）：读出来与现在一样，纳入情况都不给（不知道 ≠ 都在）
func TestBackendCoverage_OldAgentUnknown(t *testing.T) {
	src := twoBackendDomain()
	src.otel.SLOWindows["1h"].Current = []slomodel.IngressSLO{ingressOf("shop/gateway", 800, 0, 50)}
	resp, err := Domains(context.Background(), src, "c1", "1h", Environments{})
	if err != nil {
		t.Fatal(err)
	}
	d := domainOf(t, resp, "shop.example.com")
	if d.Coverage != nil || d.TargetCoverage != nil || d.BurnCoverage == nil || len(d.BurnCoverage) != 0 {
		t.Fatalf("旧版 Agent：coverage %+v，target %+v，burn %+v", d.Coverage, d.TargetCoverage, d.BurnCoverage)
	}
	if r, ok := burnOf(t, d.Budget, "1h"); !ok || r.Rate != 0 || r.Status != "good" {
		t.Fatalf("燃烧率与现在一样：%+v", r)
	}
}

// 有请求、但不在任何入口路由里的后端：数进「归不到域名」
func TestBackendCoverage_UnattributedBackends(t *testing.T) {
	src := withAgentCoverage(twoBackendDomain(), nil)
	src.otel.SLOWindows["1h"].Current = []slomodel.IngressSLO{ingressOf("shop/gateway", 800, 0, 50), ingressOf("shop/legacy", 30, 0, 50)}
	resp, err := Domains(context.Background(), src, "c1", "1h", Environments{})
	if err != nil {
		t.Fatal(err)
	}
	c := coverageOf(t, domainOf(t, resp, "shop.example.com").BurnCoverage, "1h")
	if c == nil || c.Unattributed != 1 || c.Included != 1 {
		t.Fatalf("归不到域名的后端：%+v", c)
	}
}

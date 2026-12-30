package insight

import (
	"context"
	"errors"
	"math"
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
)

type fakeSLO struct {
	resp   *model.SLODomainsResponseV2
	window string // 最近一次查的窗口
	routes []*model.SLORouteMapping
	err    error
	pages  map[string]string // 服务页的名字（没列的原样）
}

func (f *fakeSLO) ServicePageRef(_ context.Context, _, ref string) string {
	if p, ok := f.pages[ref]; ok {
		return p
	}
	return ref
}

func (f *fakeSLO) GetSLORouteMappingsByDomain(context.Context, string, string) ([]*model.SLORouteMapping, error) {
	return f.routes, f.err
}

func (f *fakeSLO) GetSLODomains(_ context.Context, _, window, _ string) (*model.SLODomainsResponseV2, error) {
	f.window = window
	return f.resp, nil
}

// domainWith 一个入口：目标窗口（7 天）里的读数（坏请求数与可用性对得上：可用性向下取到整次）；查看窗口（这段时间）里一个请求都没有，结论不看它
func domainWith(status string, availability float64, p95 int, total int64, budget *model.SLOBudget) model.DomainSLOResponseV2 {
	bad := int64(math.Ceil(float64(total)*(100-availability)/100 - 1e-9))
	return model.DomainSLOResponseV2{
		Domain: "shop.example.com", Status: status, Budget: budget, TargetWindowCollected: true,
		TargetSummary: &model.SLOMetrics{Availability: availability, P95Latency: p95, TotalRequests: total, BadRequests: bad},
		Target:        &model.SLOTargetSpec{Availability: 99.9, P95Latency: 300, WindowDays: 7},
	}
}

func f64ptr(v float64) *float64 { return &v }

func TestSLODomainInsight(t *testing.T) {
	cases := []struct {
		name     string
		domain   model.DomainSLOResponseV2
		tone     model.Tone
		headline string
		detail   []string
	}{
		{"平静：两项与目标并列、预算还剩多少", domainWith("healthy", 99.987, 120, 5000, &model.SLOBudget{RemainingPct: 87.04}),
			model.ToneOK, CodeSLODomainOK, []string{CodeSLODomainBudgetLeft}},
		{"可用性没达标，P95 也超了；预算按现在的速度会用完", domainWith("critical", 99.895, 450, 5000, &model.SLOBudget{RemainingPct: 12.3, ExhaustHours: f64ptr(5.5)}),
			model.ToneCrit, CodeSLODomainBelow, []string{CodeSLODomainSlow, CodeSLODomainExhaust}},
		{"只是慢", domainWith("warning", 99.99, 450, 5000, nil),
			model.ToneWarn, CodeSLODomainSlow, nil},
		{"两项都在目标内但预算烧得快", domainWith("warning", 99.95, 200, 5000, &model.SLOBudget{RemainingPct: 40, ExhaustHours: f64ptr(20)}),
			model.ToneWarn, CodeSLODomainBurning, []string{CodeSLODomainExhaust}},
		{"请求太少时提醒", domainWith("healthy", 100, 80, 35, nil),
			model.ToneOK, CodeSLODomainOK, []string{CodeSLODomainLowTraffic}},
		{"没有请求", domainWith("healthy", 0, 0, 0, nil),
			model.ToneUnknown, CodeSLODomainNone, nil},
		{"预算已经用完（超支时剩余是负数）：说用完了，不说还剩负数", domainWith("critical", 92.83, 5012, 5000, &model.SLOBudget{RemainingPct: -100}),
			model.ToneCrit, CodeSLODomainBelow, []string{CodeSLODomainSlow, CodeSLODomainBudgetExhausted}},
		{"预算正好用完", domainWith("critical", 99.9, 120, 5000, &model.SLOBudget{RemainingPct: 0}),
			model.ToneCrit, CodeSLODomainBurning, []string{CodeSLODomainBudgetExhausted}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			x := sloDomainInsight(&c.domain)
			got := []string{}
			for _, d := range x.Detail {
				got = append(got, d.Code)
			}
			if x.Tone != c.tone || x.Headline.Code != c.headline || len(got) != len(c.detail) {
				t.Fatalf("得到 %s %s %v，期望 %s %s %v", x.Tone, x.Headline.Code, got, c.tone, c.headline, c.detail)
			}
			for i := range got {
				if got[i] != c.detail[i] {
					t.Errorf("补充第 %d 句 %s，期望 %s", i, got[i], c.detail[i])
				}
			}
		})
	}

	// 出错的请求大半来自一个后端：紧跟在结论后面说是哪个；只有一个后端或分得散时不说
	split := domainWith("critical", 99.5, 120, 5000, nil)
	split.Services = []model.ServiceSLO{
		{Namespace: "shop", ServiceName: "web", TargetSummary: &model.SLOMetrics{BadRequests: 4}},
		{Namespace: "shop", ServiceName: "api", TargetSummary: &model.SLOMetrics{BadRequests: 46}},
	}
	if x := sloDomainInsight(&split); len(x.Detail) != 1 || x.Detail[0].Code != CodeSLODomainErrorsFrom ||
		x.Detail[0].Params["service"] != "api" || x.Detail[0].Params["pct"] != 92.0 {
		t.Errorf("出错来自哪个后端：%+v", x.Detail)
	}
	split.Services[0].TargetSummary.BadRequests = 46
	if x := sloDomainInsight(&split); len(x.Detail) != 0 {
		t.Errorf("没有过半（各一半）时不说：%+v", x.Detail)
	}

	// 可用性向下取两位：99.895 写成 99.89，不会写成和目标一样的 99.9
	x := sloDomainInsight(&cases[1].domain)
	if x.Headline.Params["availability"] != 99.89 || x.Headline.Params["target"] != 99.9 {
		t.Errorf("可用性的写法：%+v", x.Headline.Params)
	}
	if p := x.Detail[1].Params; p["exhaustSeconds"] != 19800.0 || p["pct"] != 12.3 {
		t.Errorf("预算多久用完：%+v", p)
	}
	// 和目标比的句子带上目标窗口（7 天）
	if x.Headline.Params[ParamSpan] != int64(7*24*3600) || x.Detail[0].Params[ParamSpan] != int64(7*24*3600) {
		t.Errorf("句子里的窗口：%+v %+v", x.Headline.Params, x.Detail[0].Params)
	}

	// 目标窗口这一轮没读到：不判，说没读到（不拿查看窗口顶替）
	missing := domainWith("unknown", 0, 0, 0, nil)
	missing.TargetWindowCollected, missing.TargetSummary = false, nil
	missing.Summary = &model.SLOMetrics{Availability: 100, P95Latency: 80, TotalRequests: 500}
	if x := sloDomainInsight(&missing); x.Tone != model.ToneUnknown || x.Headline.Code != CodeSLODomainNotCollected || len(x.Detail) != 0 {
		t.Errorf("目标窗口没读到：%+v", x)
	}
}

func TestBuildSLODomain(t *testing.T) {
	src := &fakeSLO{resp: &model.SLODomainsResponseV2{Domains: []model.DomainSLOResponseV2{domainWith("healthy", 99.99, 100, 5000, nil)}}}
	ctx := context.Background()
	if _, err := buildSLODomain(ctx, src, Request{Key: "shop.example.com", Window: "7d"}); err != nil || src.window != "7d" {
		t.Errorf("用页面的窗口：%v %s", err, src.window)
	}
	if _, err := buildSLODomain(ctx, src, Request{Key: "shop.example.com"}); err != nil || src.window != "24h" {
		t.Errorf("没给窗口用默认：%v %s", err, src.window)
	}
	if _, err := buildSLODomain(ctx, src, Request{Key: "shop.example.com", Window: "2d"}); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("不认识的窗口：%v", err)
	}
	if _, err := buildSLODomain(ctx, src, Request{}); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("缺 key：%v", err)
	}
	if _, err := buildSLODomain(ctx, src, Request{Key: "other.example.com"}); !errors.Is(err, ErrNotFound) {
		t.Errorf("没有这个入口：%v", err)
	}

	// 按钮：入口按路由转给的后端服务，同一个服务多条路径只列一次，最多 3 个
	src.routes = []*model.SLORouteMapping{
		{Domain: "shop.example.com", PathPrefix: "/", Namespace: "shop", ServiceName: "web"},
		{Domain: "shop.example.com", PathPrefix: "/static", Namespace: "shop", ServiceName: "web"},
		{Domain: "shop.example.com", PathPrefix: "/api", Namespace: "shop", ServiceName: "api"},
		{Domain: "shop.example.com", PathPrefix: "/x", Namespace: "", ServiceName: "broken"},
		{Domain: "shop.example.com", PathPrefix: "/a", Namespace: "shop", ServiceName: "a"},
		{Domain: "shop.example.com", PathPrefix: "/b", Namespace: "shop", ServiceName: "b"},
	}
	x, err := buildSLODomain(ctx, src, Request{Key: "shop.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	refs := []string{}
	for _, a := range x.Actions {
		if a.Code != ActionViewService {
			t.Errorf("按钮代码 %s", a.Code)
		}
		refs = append(refs, a.Target.Ref)
	}
	if len(refs) != 3 || refs[0] != "shop/web" || refs[1] != "shop/api" || refs[2] != "shop/a" {
		t.Errorf("后端服务按钮：%v", refs)
	}
	src.routes = nil
	if x, _ := buildSLODomain(ctx, src, Request{Key: "shop.example.com"}); x == nil || len(x.Actions) != 0 {
		t.Error("没有路由对应时没有按钮（不是 nil）")
	}
	src.err = errors.New("库坏了")
	if _, err := buildSLODomain(ctx, src, Request{Key: "shop.example.com"}); err == nil {
		t.Error("读路由对应失败要报错")
	}
}

// 入口页那句结论与页面同一个统计窗口（页面按顶栏的时间范围取）；不给时用默认窗口
func TestBuildSLO_UsesPageWindow(t *testing.T) {
	ctx := context.Background()
	src := &fakeSLO{resp: &model.SLODomainsResponseV2{Domains: []model.DomainSLOResponseV2{}}}
	if _, err := buildSLO(ctx, src, nil, Request{Window: "1h"}); err != nil || src.window != "1h" {
		t.Errorf("跟页面的窗口：%q %v", src.window, err)
	}
	if _, err := buildSLO(ctx, src, nil, Request{}); err != nil || src.window != "24h" {
		t.Errorf("不给时默认窗口：%q %v", src.window, err)
	}
	if _, err := buildSLO(ctx, src, nil, Request{Window: "2d"}); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("不认识的窗口报参数错：%v", err)
	}
}

// 「看 <服务>」指向服务页认的名字：路由写的 K8s Service 名与链路名不同时，指向链路名那一页；指向同一页的只列一次
func TestBuildSLODomain_ViewServiceByRule(t *testing.T) {
	src := &fakeSLO{
		resp: &model.SLODomainsResponseV2{Domains: []model.DomainSLOResponseV2{domainWith("healthy", 99.99, 100, 5000, nil)}},
		routes: []*model.SLORouteMapping{
			{Domain: "shop.example.com", PathPrefix: "/", Namespace: "shop", ServiceName: "gateway"},
			{Domain: "shop.example.com", PathPrefix: "/ws", Namespace: "shop", ServiceName: "gateway-ws"},
		},
		pages: map[string]string{"shop/gateway": "shop/gateway-dev", "shop/gateway-ws": "shop/gateway-dev"},
	}
	x, err := buildSLODomain(context.Background(), src, Request{Key: "shop.example.com"})
	if err != nil {
		t.Fatal(err)
	}
	if len(x.Actions) != 1 || x.Actions[0].Target.Ref != "shop/gateway-dev" {
		t.Errorf("按钮指向链路名那一页、只列一次：%+v", x.Actions)
	}
}

// 没达标按次数判（与入口状态同一个判法）：20,000,000 次错 20,001 次（允许 20,000 次）是没达标，即使四舍五入后的可用性显示 99.9%；
// 恰好错 20,000 次是达标（阳性对照）
func TestSLODomainInsight_BelowByCounts(t *testing.T) {
	d := domainWith("critical", 99.9, 120, 20000000, nil)
	d.TargetSummary.BadRequests = 20001
	if x := sloDomainInsight(&d); x.Headline.Code != CodeSLODomainBelow {
		t.Errorf("错 20001 次：%s，want %s", x.Headline.Code, CodeSLODomainBelow)
	}
	d = domainWith("healthy", 99.9, 120, 20000000, nil)
	d.TargetSummary.BadRequests = 20000
	if x := sloDomainInsight(&d); x.Headline.Code != CodeSLODomainOK {
		t.Errorf("错 20000 次：%s，want %s", x.Headline.Code, CodeSLODomainOK)
	}
}

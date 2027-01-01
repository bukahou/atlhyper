package insight

import (
	"context"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

func TestSLOInsight(t *testing.T) {
	domains := []model.DomainSLOResponseV2{
		{Domain: "a.example.com", Status: "healthy", ErrorBudgetRemaining: f64ptr(90)},
		{Domain: "b.example.com", Status: "warning", ErrorBudgetRemaining: f64ptr(30)},
		{Domain: "c.example.com", Status: "critical", ErrorBudgetRemaining: f64ptr(10)},
		{Domain: "d.example.com", Status: "critical", ErrorBudgetRemaining: f64ptr(0)},
	}
	resp := &model.SLODomainsResponseV2{Domains: domains, Summary: model.SLOSummary{CriticalCount: 2, WarningCount: 1, Judged: 4, Passing: 1, WindowDays: 7,
		TightestBudget: &model.SLOHostValue{Host: "d.example.com", Value: 0}, Slowest: &model.SLOHostValue{Host: "b.example.com", Value: 540}}}
	x := sloInsight(resp)
	if x.Tone != model.ToneCrit || x.Headline.Code != phrases.CodeSLOBreaching || x.Headline.Params["host"] != "d.example.com" || x.Headline.Params["count"] != 3 ||
		x.Headline.Params[ParamSpan] != int64(7*24*3600) {
		t.Errorf("有没达标的（带上目标窗口）：%+v", x.Headline)
	}
	if len(x.Detail) != 0 || len(x.Actions) != 0 {
		t.Errorf("表里看得到的（剩得最少的、最慢的）不再说一遍：%+v %+v", x.Detail, x.Actions)
	}

	resp.Summary.CriticalCount = 0
	if x := sloInsight(resp); x.Tone != model.ToneWarn || x.Headline.Code != phrases.CodeSLOBreaching || x.Headline.Params["count"] != 1 {
		t.Errorf("只是慢：也是没达标，语气轻一档：%+v", x)
	}
	ok := sloInsight(&model.SLODomainsResponseV2{Domains: domains[:1], Summary: model.SLOSummary{Judged: 1, Passing: 1, TightestBudget: &model.SLOHostValue{Host: "a.example.com", Value: 90}}})
	if ok.Tone != model.ToneOK || ok.Headline.Code != phrases.CodeSLOOK || len(ok.Actions) != 0 || ok.Headline.Params[ParamSpan] != SpanMixed {
		t.Errorf("都达标（目标窗口不一样时 span 为 mixed）：%+v", ok)
	}
	if none := sloInsight(&model.SLODomainsResponseV2{}); none.Headline.Code != phrases.CodeSLONone {
		t.Errorf("没有入口：%+v", none)
	}
}

// 都没有请求时不说「都达标」；部分没请求时说达标的几个，另说几个没有请求
func TestSLOInsight_NoTraffic(t *testing.T) {
	quiet := []model.DomainSLOResponseV2{{Domain: "a.example.com", Status: "unknown"}, {Domain: "b.example.com", Status: "unknown"}}
	if x := sloInsight(&model.SLODomainsResponseV2{Domains: quiet, Summary: model.SLOSummary{NoData: 2}}); x.Headline.Code != phrases.CodeSLONoTraffic || x.Tone != model.ToneUnknown {
		t.Errorf("都没有请求：%+v", x)
	}
	mixed := append([]model.DomainSLOResponseV2{{Domain: "c.example.com", Status: "healthy"}}, quiet...)
	x := sloInsight(&model.SLODomainsResponseV2{Domains: mixed, Summary: model.SLOSummary{NoData: 2, Judged: 1, Passing: 1}})
	if x.Headline.Code != phrases.CodeSLOOK || x.Headline.Params["total"] != 1 {
		t.Errorf("达标的只算有请求的：%+v", x.Headline)
	}
	found := false
	for _, d := range x.Detail {
		found = found || (d.Code == phrases.CodeSLOQuietDomains && d.Params["count"] == 2)
	}
	if !found {
		t.Errorf("要另说几个没有请求：%+v", x.Detail)
	}
	// 目标窗口这一轮都没读到：说没读到，不说「都没有请求」
	if x := sloInsight(&model.SLODomainsResponseV2{Domains: quiet, Summary: model.SLOSummary{NotCollected: 2}}); x.Headline.Code != phrases.CodeSLONotCollected || x.Tone != model.ToneUnknown || x.Headline.Params["count"] != 2 {
		t.Errorf("都没读到：%+v", x)
	}
	// 部分没读到：另说一句
	x = sloInsight(&model.SLODomainsResponseV2{Domains: mixed, Summary: model.SLOSummary{NotCollected: 2, Judged: 1, Passing: 1}})
	found = false
	for _, d := range x.Detail {
		found = found || (d.Code == phrases.CodeSLONotCollected && d.Params["count"] == 2)
	}
	if x.Headline.Code != phrases.CodeSLOOK || !found {
		t.Errorf("部分没读到：%+v", x)
	}
}

// 多久用完：按现在的速度最先用完错误预算的入口；证书快到期：探测判出快到期的个数与最早到期的那个（与 SLO 页「从外面看」同一份）
func TestSLOInsight_ExhaustAndCerts(t *testing.T) {
	domains := []model.DomainSLOResponseV2{
		{Domain: "a.example.com", Status: "warning", Budget: &model.SLOBudget{RemainingPct: 69, ExhaustHours: f64ptr(3.2)}},
		{Domain: "b.example.com", Status: "healthy", Budget: &model.SLOBudget{RemainingPct: 88}}, // 窗口内用不完
		{Domain: "c.example.com", Status: "warning", Budget: &model.SLOBudget{RemainingPct: 40, ExhaustHours: f64ptr(20)}},
	}
	resp := &model.SLODomainsResponseV2{Domains: domains, Summary: model.SLOSummary{WarningCount: 2, Judged: 3, Passing: 1,
		TightestBudget: &model.SLOHostValue{Host: "c.example.com", Value: 40}}}
	domains[0].Probe = &model.ProbeItem{Host: "a.example.com", Cert: &model.ProbeCert{DaysLeft: 80}}
	domains[2].Probe = &model.ProbeItem{Host: "c.example.com"}
	for _, it := range []model.ProbeItem{ // 只有探测、没有请求的
		{Host: "admin.example.com", Cert: &model.ProbeCert{DaysLeft: 5, Expiring: true}},
		{Host: "docs.example.com", Cert: &model.ProbeCert{DaysLeft: 3, Expiring: true}},
		{Host: "renewing.example.com", Cert: &model.ProbeCert{DaysLeft: 2, Renewing: true}},
	} {
		resp.Domains = append(resp.Domains, model.DomainSLOResponseV2{Domain: it.Host, Status: "unknown", Probe: &it})
	}
	x := sloInsight(resp)
	var exhaust, cert *model.Phrase
	for i := range x.Detail {
		switch x.Detail[i].Code {
		case phrases.CodeSLOExhaust:
			exhaust = &x.Detail[i]
		case phrases.CodeSLOCertExpiring:
			cert = &x.Detail[i]
		}
	}
	if exhaust == nil || exhaust.Params["host"] != "a.example.com" || exhaust.Params["exhaustSeconds"] != 11520.0 {
		t.Errorf("最先用完的入口与多久：%+v", exhaust)
	}
	if cert == nil || cert.Params["host"] != "docs.example.com" || cert.Params["daysLeft"] != 3 || cert.Params["count"] != 2 {
		t.Errorf("快到期的证书（续过期的不算）：%+v", cert)
	}
	if x.Tone != model.ToneWarn {
		t.Errorf("语气不因这两句改变：%s", x.Tone)
	}

	calm := sloInsight(&model.SLODomainsResponseV2{Domains: domains[1:2], Summary: model.SLOSummary{Judged: 1, Passing: 1}})
	for _, d := range calm.Detail {
		if d.Code == phrases.CodeSLOExhaust || d.Code == phrases.CodeSLOCertExpiring {
			t.Errorf("用不完、证书不快到期时不说：%+v", calm.Detail)
		}
	}
}

// 从外面打不开的先说（粗体那句），达标与否的话退到后面；语气按它定
func TestSLOInsight_OutsideDown(t *testing.T) {
	down := &model.ProbeItem{State: model.ProbeStateDown}
	resp := &model.SLODomainsResponseV2{Summary: model.SLOSummary{Judged: 1, Passing: 1}, Domains: []model.DomainSLOResponseV2{
		{Domain: "b.example.com", Status: "unknown", Probe: down}, {Domain: "a.example.com", Status: "healthy", Probe: down},
		{Domain: "c.example.com", Status: "healthy", Probe: &model.ProbeItem{State: model.ProbeStateFailing}},
	}}
	x := sloInsight(resp)
	if x.Tone != model.ToneCrit || x.Headline.Code != phrases.CodeSLOOutsideDown || x.Headline.Params["host"] != "b.example.com" || x.Headline.Params["count"] != 2 {
		t.Errorf("粗体那句：%+v", x)
	}
	if len(x.Detail) == 0 || x.Detail[0].Code != phrases.CodeSLOOK {
		t.Errorf("达标与否接着说：%+v", x.Detail)
	}
}

type fakeSLO struct {
	resp *model.SLODomainsResponseV2
	env  string
}

func (f *fakeSLO) GetSLOPage(_ context.Context, _, _, envGroup string) (*model.SLODomainsResponseV2, error) {
	f.env = envGroup
	return f.resp, nil
}

// 结论说的就是页面那张表：看哪一组环境一起带过去
func TestBuildSLO_SamePageAsTheTable(t *testing.T) {
	src := &fakeSLO{resp: &model.SLODomainsResponseV2{Domains: []model.DomainSLOResponseV2{{Domain: "a.example.com", Status: "healthy"}}, Summary: model.SLOSummary{Judged: 1, Passing: 1}}}
	x, err := buildSLO(context.Background(), src, Request{EnvGroup: "dev"})
	if err != nil || x.Headline.Code != phrases.CodeSLOOK || src.env != "dev" {
		t.Fatalf("%+v %v，环境 %q", x, err, src.env)
	}
}

// 数据还太少的入口：先不下结论，不说没达标；数据不满目标窗口但够判的：照判，另补一句只有多久的数据；满了的一句都不多
func TestSLOInsight_PartialData(t *testing.T) {
	span := int64(600)
	early := model.DomainSLOResponseV2{Domain: "shop.example.com", Status: "unknown", TargetWindowCollected: true, Target: &model.SLOTargetSpec{Availability: 99.9, WindowDays: 7},
		TargetSummary: &model.SLOMetrics{TotalRequests: 60, BadRequests: 1, Availability: 98.33}, PartialData: &model.SLOPartialData{SpanSeconds: span}}
	all := sloInsight(&model.SLODomainsResponseV2{Domains: []model.DomainSLOResponseV2{early}, Summary: model.SLOSummary{Total: 1, TooEarly: 1, DataSpanSeconds: &span}})
	if all.Tone != model.ToneUnknown || all.Headline.Code != phrases.CodeSLOTooEarly || all.Headline.Params["dataSeconds"] != span || len(all.Detail) != 0 {
		t.Errorf("都太少：%+v", all)
	}
	has := func(ds []model.Phrase, code string) bool {
		return slices.ContainsFunc(ds, func(p model.Phrase) bool { return p.Code == code })
	}
	enough := early
	enough.Status, enough.PartialData, enough.TargetSummary = "healthy", &model.SLOPartialData{SpanSeconds: 18000, Enough: true}, &model.SLOMetrics{TotalRequests: 6000, Availability: 100}
	mixed := sloInsight(&model.SLODomainsResponseV2{Domains: []model.DomainSLOResponseV2{early, enough}, Summary: model.SLOSummary{Total: 2, Judged: 1, Passing: 1, TooEarly: 1, DataSpanSeconds: &span}})
	if mixed.Headline.Code != phrases.CodeSLOOK || !has(mixed.Detail, phrases.CodeSLOTooEarly) || !has(mixed.Detail, phrases.CodeSLOPartialData) {
		t.Errorf("有的够有的不够：%+v", mixed)
	}
}

func f64ptr(v float64) *float64 { return &v }

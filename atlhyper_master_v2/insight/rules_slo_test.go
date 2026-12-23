package insight

import (
	"context"
	"errors"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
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
	x := sloInsight(resp, nil)
	if x.Tone != model.ToneCrit || x.Headline.Code != CodeSLOBreaching || x.Headline.Params["host"] != "d.example.com" || x.Headline.Params["count"] != 2 ||
		x.Headline.Params[ParamSpan] != int64(7*24*3600) {
		t.Errorf("有没达标的（带上目标窗口）：%+v", x.Headline)
	}
	if len(x.Detail) != 2 || x.Detail[1].Params["p95Ms"] != 540.0 || len(x.Actions) != 1 || x.Actions[0].Target.Ref != "d.example.com" {
		t.Errorf("补充与按钮：%+v %+v", x.Detail, x.Actions)
	}

	resp.Summary.CriticalCount = 0
	if x := sloInsight(resp, nil); x.Tone != model.ToneWarn || x.Headline.Code != CodeSLOAtRisk {
		t.Errorf("只有告警：%+v", x)
	}
	ok := sloInsight(&model.SLODomainsResponseV2{Domains: domains[:1], Summary: model.SLOSummary{Judged: 1, Passing: 1, TightestBudget: &model.SLOHostValue{Host: "a.example.com", Value: 90}}}, nil)
	if ok.Tone != model.ToneOK || ok.Headline.Code != CodeSLOOK || len(ok.Actions) != 0 || ok.Headline.Params[ParamSpan] != SpanMixed {
		t.Errorf("都达标（目标窗口不一样时 span 为 mixed）：%+v", ok)
	}
	if none := sloInsight(&model.SLODomainsResponseV2{}, nil); none.Headline.Code != CodeSLONone {
		t.Errorf("没有入口：%+v", none)
	}
}

// 都没有请求时不说「都达标」；部分没请求时说达标的几个，另说几个没有请求
func TestSLOInsight_NoTraffic(t *testing.T) {
	quiet := []model.DomainSLOResponseV2{{Domain: "a.example.com", Status: "unknown"}, {Domain: "b.example.com", Status: "unknown"}}
	if x := sloInsight(&model.SLODomainsResponseV2{Domains: quiet, Summary: model.SLOSummary{NoData: 2}}, nil); x.Headline.Code != CodeSLONoTraffic || x.Tone != model.ToneUnknown {
		t.Errorf("都没有请求：%+v", x)
	}
	mixed := append([]model.DomainSLOResponseV2{{Domain: "c.example.com", Status: "healthy"}}, quiet...)
	x := sloInsight(&model.SLODomainsResponseV2{Domains: mixed, Summary: model.SLOSummary{NoData: 2, Judged: 1, Passing: 1}}, nil)
	if x.Headline.Code != CodeSLOOK || x.Headline.Params["total"] != 1 {
		t.Errorf("达标的只算有请求的：%+v", x.Headline)
	}
	found := false
	for _, d := range x.Detail {
		found = found || (d.Code == CodeSLOQuietDomains && d.Params["count"] == 2)
	}
	if !found {
		t.Errorf("要另说几个没有请求：%+v", x.Detail)
	}
	// 目标窗口这一轮都没读到：说没读到，不说「都没有请求」
	if x := sloInsight(&model.SLODomainsResponseV2{Domains: quiet, Summary: model.SLOSummary{NotCollected: 2}}, nil); x.Headline.Code != CodeSLONotCollected || x.Tone != model.ToneUnknown || x.Headline.Params["count"] != 2 {
		t.Errorf("都没读到：%+v", x)
	}
	// 部分没读到：另说一句
	x = sloInsight(&model.SLODomainsResponseV2{Domains: mixed, Summary: model.SLOSummary{NotCollected: 2, Judged: 1, Passing: 1}}, nil)
	found = false
	for _, d := range x.Detail {
		found = found || (d.Code == CodeSLONotCollected && d.Params["count"] == 2)
	}
	if x.Headline.Code != CodeSLOOK || !found {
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
	probes := &model.ProbeList{Items: []model.ProbeItem{
		{Host: "a.example.com", Cert: &model.ProbeCert{DaysLeft: 80}},
		{Host: "admin.example.com", Cert: &model.ProbeCert{DaysLeft: 5, Expiring: true}},
		{Host: "docs.example.com", Cert: &model.ProbeCert{DaysLeft: 3, Expiring: true}},
		{Host: "renewing.example.com", Cert: &model.ProbeCert{DaysLeft: 2, Renewing: true}},
		{Host: "none.example.com"},
	}}
	x := sloInsight(resp, probes)
	var exhaust, cert *model.Phrase
	for i := range x.Detail {
		switch x.Detail[i].Code {
		case CodeSLOExhaust:
			exhaust = &x.Detail[i]
		case CodeSLOCertExpiring:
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

	calm := sloInsight(&model.SLODomainsResponseV2{Domains: domains[1:2], Summary: model.SLOSummary{Judged: 1, Passing: 1}}, &model.ProbeList{Items: probes.Items[:1]})
	for _, d := range calm.Detail {
		if d.Code == CodeSLOExhaust || d.Code == CodeSLOCertExpiring {
			t.Errorf("用不完、证书不快到期时不说：%+v", calm.Detail)
		}
	}
}

type fakeProbeList struct {
	list *model.ProbeList
	err  error
}

func (f fakeProbeList) List(context.Context, string) (*model.ProbeList, error) { return f.list, f.err }

// 探测列表取不到时：结论照出，只是不说证书（不当成「没有快到期的」报错）
func TestBuildSLO_ProbesUnavailable(t *testing.T) {
	src := &fakeSLO{resp: &model.SLODomainsResponseV2{Domains: []model.DomainSLOResponseV2{{Domain: "a.example.com", Status: "healthy"}}, Summary: model.SLOSummary{Judged: 1, Passing: 1}}}
	x, err := buildSLO(context.Background(), src, fakeProbeList{err: errors.New("agent timeout")}, Request{})
	if err != nil || x == nil || x.Headline.Code != CodeSLOOK {
		t.Fatalf("%+v %v", x, err)
	}
	expiring := &model.ProbeList{Items: []model.ProbeItem{{Host: "a.example.com", Cert: &model.ProbeCert{DaysLeft: 3, Expiring: true}}}}
	x, _ = buildSLO(context.Background(), src, fakeProbeList{list: expiring}, Request{})
	if n := len(x.Detail); n == 0 || x.Detail[n-1].Code != CodeSLOCertExpiring {
		t.Errorf("取得到时说证书：%+v", x.Detail)
	}
}

// 预算剩得最少的那个已经用完（超支时剩余是负数）：说「已经用完」与用完的一共几个，不说「还剩 -100%」
func TestSLOInsight_BudgetExhausted(t *testing.T) {
	domains := []model.DomainSLOResponseV2{
		{Domain: "a.example.com", Status: "critical", ErrorBudgetRemaining: f64ptr(-100)},
		{Domain: "b.example.com", Status: "critical", ErrorBudgetRemaining: f64ptr(0)},
		{Domain: "c.example.com", Status: "healthy", ErrorBudgetRemaining: f64ptr(40)},
	}
	resp := &model.SLODomainsResponseV2{Domains: domains, Summary: model.SLOSummary{CriticalCount: 2, Judged: 3, Passing: 1,
		TightestBudget: &model.SLOHostValue{Host: "a.example.com", Value: -100}}}
	x := sloInsight(resp, nil)
	var exhausted *model.Phrase
	for i := range x.Detail {
		switch x.Detail[i].Code {
		case CodeSLOTightest:
			t.Errorf("用完了不再说还剩多少：%+v", x.Detail[i])
		case CodeSLOBudgetExhausted:
			exhausted = &x.Detail[i]
		}
	}
	if exhausted == nil || exhausted.Params["host"] != "a.example.com" || exhausted.Params["count"] != 2 {
		t.Errorf("用完的入口与一共几个：%+v", x.Detail)
	}

	resp.Summary.TightestBudget = &model.SLOHostValue{Host: "c.example.com", Value: 40}
	x = sloInsight(&model.SLODomainsResponseV2{Domains: domains[2:], Summary: resp.Summary}, nil)
	if len(x.Detail) == 0 || x.Detail[0].Code != CodeSLOTightest || x.Detail[0].Params["pct"] != 40.0 {
		t.Errorf("没用完时照旧说还剩多少：%+v", x.Detail)
	}
}

// 数据还太少的入口：先不下结论，不说没达标；数据不满目标窗口但够判的：照判，另补一句只有多久的数据；满了的一句都不多
func TestSLOInsight_PartialData(t *testing.T) {
	span := int64(600)
	early := model.DomainSLOResponseV2{Domain: "shop.example.com", Status: "unknown", TargetWindowCollected: true, Target: &model.SLOTargetSpec{Availability: 99.9, WindowDays: 7},
		TargetSummary: &model.SLOMetrics{TotalRequests: 60, BadRequests: 1, Availability: 98.33}, PartialData: &model.SLOPartialData{SpanSeconds: span}}
	all := sloInsight(&model.SLODomainsResponseV2{Domains: []model.DomainSLOResponseV2{early}, Summary: model.SLOSummary{Total: 1, TooEarly: 1, DataSpanSeconds: &span}}, nil)
	if all.Tone != model.ToneUnknown || all.Headline.Code != CodeSLOTooEarly || all.Headline.Params["dataSeconds"] != span || len(all.Detail) != 0 {
		t.Errorf("都太少：%+v", all)
	}
	if one := sloDomainInsight(&early); one.Tone != model.ToneUnknown || one.Headline.Code != CodeSLODomainTooEarly || len(one.Detail) != 0 {
		t.Errorf("一个入口：%+v", one)
	}
	has := func(ds []model.Phrase, code string) bool {
		return slices.ContainsFunc(ds, func(p model.Phrase) bool { return p.Code == code })
	}
	enough := early
	enough.Status, enough.PartialData, enough.TargetSummary = "healthy", &model.SLOPartialData{SpanSeconds: 18000, Enough: true}, &model.SLOMetrics{TotalRequests: 6000, Availability: 100}
	if one := sloDomainInsight(&enough); one.Headline.Code == CodeSLODomainTooEarly || !has(one.Detail, CodeSLOPartialData) {
		t.Errorf("够判的照判、补一句：%+v", one)
	}
	mixed := sloInsight(&model.SLODomainsResponseV2{Domains: []model.DomainSLOResponseV2{early, enough}, Summary: model.SLOSummary{Total: 2, Judged: 1, Passing: 1, TooEarly: 1, DataSpanSeconds: &span}}, nil)
	if mixed.Headline.Code != CodeSLOOK || !has(mixed.Detail, CodeSLOTooEarly) || !has(mixed.Detail, CodeSLOPartialData) {
		t.Errorf("有的够有的不够：%+v", mixed)
	}
	full := enough
	full.PartialData = nil
	if one := sloDomainInsight(&full); has(one.Detail, CodeSLOPartialData) {
		t.Errorf("满了不多说：%+v", one)
	}
}

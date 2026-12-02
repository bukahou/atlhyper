package insight

import (
	"testing"

	"AtlHyper/atlhyper_master_v2/model"
)

func TestSLOInsight(t *testing.T) {
	domains := []model.DomainSLOResponseV2{
		{Domain: "a.example.com", Status: "healthy", ErrorBudgetRemaining: 90},
		{Domain: "b.example.com", Status: "warning", ErrorBudgetRemaining: 30},
		{Domain: "c.example.com", Status: "critical", ErrorBudgetRemaining: 10},
		{Domain: "d.example.com", Status: "critical", ErrorBudgetRemaining: 0},
	}
	resp := &model.SLODomainsResponseV2{Domains: domains, Summary: model.SLOSummary{CriticalCount: 2, WarningCount: 1,
		TightestBudget: &model.SLOHostValue{Host: "d.example.com", Value: 0}, Slowest: &model.SLOHostValue{Host: "b.example.com", Value: 540}}}
	x := sloInsight(resp)
	if x.Tone != model.ToneCrit || x.Headline.Code != CodeSLOBreaching || x.Headline.Params["host"] != "d.example.com" || x.Headline.Params["count"] != 2 {
		t.Errorf("有没达标的：%+v", x.Headline)
	}
	if len(x.Detail) != 2 || x.Detail[1].Params["p95Ms"] != 540.0 || len(x.Actions) != 1 || x.Actions[0].Target.Ref != "d.example.com" {
		t.Errorf("补充与按钮：%+v %+v", x.Detail, x.Actions)
	}

	resp.Summary.CriticalCount = 0
	if x := sloInsight(resp); x.Tone != model.ToneWarn || x.Headline.Code != CodeSLOAtRisk {
		t.Errorf("只有告警：%+v", x)
	}
	ok := sloInsight(&model.SLODomainsResponseV2{Domains: domains[:1], Summary: model.SLOSummary{TightestBudget: &model.SLOHostValue{Host: "a.example.com", Value: 90}}})
	if ok.Tone != model.ToneOK || ok.Headline.Code != CodeSLOOK || len(ok.Actions) != 0 {
		t.Errorf("都达标：%+v", ok)
	}
	if none := sloInsight(&model.SLODomainsResponseV2{}); none.Headline.Code != CodeSLONone {
		t.Errorf("没有入口：%+v", none)
	}
}

// 都没有请求时不说「都达标」；部分没请求时说达标的几个，另说几个没有请求
func TestSLOInsight_NoTraffic(t *testing.T) {
	quiet := []model.DomainSLOResponseV2{{Domain: "a.example.com", Status: "unknown"}, {Domain: "b.example.com", Status: "unknown"}}
	if x := sloInsight(&model.SLODomainsResponseV2{Domains: quiet, Summary: model.SLOSummary{NoData: 2}}); x.Headline.Code != CodeSLONoTraffic || x.Tone != model.ToneUnknown {
		t.Errorf("都没有请求：%+v", x)
	}
	mixed := append([]model.DomainSLOResponseV2{{Domain: "c.example.com", Status: "healthy"}}, quiet...)
	x := sloInsight(&model.SLODomainsResponseV2{Domains: mixed, Summary: model.SLOSummary{NoData: 2}})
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
}

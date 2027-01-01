package sloview

import (
	"context"
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/intake/agentquery"
	"AtlHyper/atlhyper_master/shared/model"
	slomodel "AtlHyper/model_v3/slo"
)

type fakeProbeSource struct {
	list *model.ProbeList
	err  error
}

func (f fakeProbeSource) List(ctx context.Context, _ string) (*model.ProbeList, error) {
	if _, limited := ctx.Deadline(); !limited {
		return nil, errors.New("没有期限")
	}
	return f.list, f.err
}

func probedAs(host, state, env string) model.ProbeItem {
	return model.ProbeItem{Host: host, State: state, EnvGroup: env, Last: &model.ProbeLast{Scheme: "https"}}
}

func pageOf(t *testing.T, src ProbeSource, envs Environments) *model.SLODomainsResponseV2 {
	t.Helper()
	resp, err := Page(context.Background(), fallbackSource(), src, "c1", slomodel.DefaultWindow, envs, strings.ToUpper)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func hostsOf(resp *model.SLODomainsResponseV2) (out []string) {
	for _, d := range resp.Domains {
		out = append(out, d.Domain)
	}
	return out
}

// 从外面打开的结果放在各自那一行；只有探测、没有请求的网址也占一行，算作没有请求的；打不开的排在最前
func TestPage_OneTableWithProbes(t *testing.T) {
	list := &model.ProbeList{Reason: model.ProbeReasonNoOTLPEndpoint, Items: []model.ProbeItem{
		probedAs("shop.example.com", model.ProbeStateOK, ""), probedAs("docs.example.com", model.ProbeStateDown, ""), probedAs("alpha.example.com", model.ProbeStateOK, "")}}
	resp := pageOf(t, fakeProbeSource{list: list}, Environments{})
	got := hostsOf(resp)
	if len(got) != 4 || got[0] != "docs.example.com" || got[1] != "shop.example.com" || got[2] != "alpha.example.com" || got[3] != "quiet.example.com" {
		t.Fatalf("先后：%v", got)
	}
	docs := resp.Domains[0]
	if docs.Probe == nil || docs.Outlook.Code != model.SLOOutlookNoRequests || docs.Target == nil || docs.Services == nil || len(docs.Bars7d) == 0 || docs.BurnCoverage == nil || docs.Status != statusUnknown {
		t.Errorf("只有探测的一行：%+v", docs)
	}
	if resp.Domains[1].Probe == nil || resp.Domains[1].TargetSummary == nil || resp.Domains[3].Probe != nil {
		t.Errorf("有请求的带着探测、没探测的为空：%+v", resp.Domains)
	}
	if resp.Summary.Total != 4 || resp.Summary.NoData != 3 || resp.Summary.Judged != 1 || resp.Summary.TotalServices != 2 {
		t.Errorf("汇总与表对得上：%+v", resp.Summary)
	}
	if resp.Probes != (model.SLOProbes{Reason: model.ProbeReasonNoOTLPEndpoint}) {
		t.Errorf("%+v", resp.Probes)
	}
}

// 探测这一次没取到：入口照列，写明没取到的原因，不说成没有探测
func TestPage_ProbesUnread(t *testing.T) {
	resp := pageOf(t, fakeProbeSource{err: context.DeadlineExceeded}, Environments{})
	if len(resp.Domains) != 2 || resp.Probes.Unread != agentquery.FailureTimeout || resp.Domains[0].Probe != nil {
		t.Errorf("%v %+v", hostsOf(resp), resp.Probes)
	}
	if none := pageOf(t, nil, Environments{}); none.Probes != (model.SLOProbes{}) || len(none.Domains) != 2 {
		t.Errorf("没接探测：%+v", none.Probes)
	}
}

// 只看一组环境：别的环境的不列；说不出是哪一组的一直列着，⛔ 有请求的不能因此写成「只有探测」
func TestPage_OneEnvironment(t *testing.T) {
	envs := Environments{Only: "production", Of: func(d model.DomainSLOResponseV2) string {
		if d.Domain == "quiet.example.com" {
			return "dev"
		}
		return ""
	}}
	list := &model.ProbeList{Items: []model.ProbeItem{probedAs("shop.example.com", model.ProbeStateOK, ""), probedAs("quiet.example.com", model.ProbeStateOK, "dev"),
		probedAs("dev-only.example.com", model.ProbeStateOK, "dev"), probedAs("live-only.example.com", model.ProbeStateOK, "production")}}
	resp := pageOf(t, fakeProbeSource{list: list}, envs)
	if got := hostsOf(resp); len(got) != 2 || got[0] != "shop.example.com" || got[1] != "live-only.example.com" {
		t.Fatalf("%v", got)
	}
	if resp.Domains[0].TargetSummary == nil || resp.Domains[1].EnvGroup != "production" || resp.Summary.Total != 2 {
		t.Errorf("%+v %+v", resp.Domains[0], resp.Summary)
	}
}

// 点服务进它的服务页：用服务页认的名字（路由写的 K8s 名字与链路里的可能不同）
func TestPage_ServicePageNames(t *testing.T) {
	resp, err := Page(context.Background(), mappedSource{fallbackSource()}, nil, "c1", slomodel.DefaultWindow, Environments{}, func(ref string) string {
		return map[string]string{"shop/web": "store/storefront"}[ref]
	})
	if err != nil {
		t.Fatal(err)
	}
	if s := domainOf(t, resp, "shop.example.com").Services[0]; s.PageNamespace != "store" || s.PageService != "storefront" || s.ServiceName != "web" {
		t.Errorf("%+v", s)
	}
}

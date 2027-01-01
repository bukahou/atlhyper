package insight

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/apm"
)

// calmStub 平时那一块的数据来源：都读得到、什么事都没有；要哪一样不一样就改哪一样
type calmStub struct {
	BriefSource
	ov        *model.IncidentsOverview
	risk      *aiops.ClusterRisk
	sig       *model.OverviewSignals
	slo       *model.SLOSummary
	fresh     *model.FreshnessResponse
	domains   []model.DomainSLOResponseV2
	services  []model.ServiceRow
	nearLimit []aiops.MemoryNearLimit

	ovErr, sigErr, freshErr, riskErr, domainsErr, servicesErr error
}

func freshness(k8s, metricsStatus model.FreshnessStatus) *model.FreshnessResponse {
	at := "2026-11-30T05:10:00Z"
	return &model.FreshnessResponse{Headline: model.FreshnessHeadline{Status: k8s, At: &at},
		Signals: []model.SignalFreshnessItem{{Signal: "metrics", Status: metricsStatus, LastDataAt: at}, {Signal: "k8s", Status: k8s, LastDataAt: at}}}
}

func calm() *calmStub {
	return &calmStub{ov: &model.IncidentsOverview{}, risk: &aiops.ClusterRisk{}, sig: &model.OverviewSignals{Services: 18, Nodes: 4}, slo: &model.SLOSummary{Total: 17},
		fresh: freshness(model.FreshnessLive, model.FreshnessLive)}
}

func (s *calmStub) GetIncidentsOverview(context.Context, string, *time.Location, time.Time) (*model.IncidentsOverview, error) {
	return s.ov, s.ovErr
}
func (s *calmStub) GetAIOpsClusterRisk(context.Context, string) (*aiops.ClusterRisk, error) {
	return s.risk, s.riskErr
}
func (s *calmStub) GetOverviewSignals(context.Context, string) (*model.OverviewSignals, error) {
	return s.sig, s.sigErr
}
func (s *calmStub) GetSLOSummary(context.Context, string) (*model.SLOSummary, error) {
	return s.slo, nil
}
func (s *calmStub) GetSignalFreshness(context.Context, string) (*model.FreshnessResponse, error) {
	return s.fresh, s.freshErr
}

func (s *calmStub) ListServiceRows(context.Context, string, *model.APMWindow, apm.ServiceScope) (*model.ServiceListView, error) {
	rows := s.services
	for i := len(rows); i < 18 && s.services == nil; i++ {
		rows = append(rows, model.ServiceRow{Name: fmt.Sprintf("svc-%d", i), Namespace: "shop", Status: stOK})
	}
	return &model.ServiceListView{Items: rows, Facets: model.ServiceFacets{Health: model.ServiceHealthOf(rows)}}, s.servicesErr
}

func (s *calmStub) MemoryNearLimit(string) []aiops.MemoryNearLimit { return s.nearLimit }

func (s *calmStub) GetSLODomains(context.Context, string, string, string) (*model.SLODomainsResponseV2, error) {
	return &model.SLODomainsResponseV2{Domains: s.domains}, s.domainsErr
}

func (s *calmStub) brief(t *testing.T) *model.OverviewBrief {
	t.Helper()
	b, err := NewBriefer(s).Brief(context.Background(), "c1", briefNow, false)
	if err != nil || b.State != model.BriefStateCalm || b.Calm == nil {
		t.Fatalf("应是平时的简报：%+v %v", b, err)
	}
	return b
}

// 五种说法分开：没有出事 / 还在学 / 读不到 / 集群失联 / 监控断了；后三种不说没有出事
func TestCalm_FiveStates(t *testing.T) {
	since := briefNow.Add(-10 * time.Minute).Format(time.RFC3339)
	broken := errors.New("db locked")
	cases := map[string]struct {
		set         func(*calmStub)
		pill, title string
	}{
		"没有出事":      {func(*calmStub) {}, model.BriefPillAllClear, phrases.CodeBriefCalm},
		"入口没达标不改标题": {func(s *calmStub) { s.slo = &model.SLOSummary{Total: 17, Judged: 5, Passing: 3} }, model.BriefPillAllClear, phrases.CodeBriefCalm},
		"有异常信号不改标题": {func(s *calmStub) { s.risk = &aiops.ClusterRisk{AnomalyCount: 2} }, model.BriefPillAllClear, phrases.CodeBriefCalm},
		"没装遥测":      {func(s *calmStub) { s.fresh = freshness(model.FreshnessLive, model.FreshnessNotInstalled) }, model.BriefPillAllClear, phrases.CodeBriefCalm},
		"还在学":       {func(s *calmStub) { s.ov.WatchedSince = &since }, model.BriefPillLearning, phrases.CodeBriefCalmLearning},
		"事件读不到":     {func(s *calmStub) { s.ovErr = broken }, model.BriefPillUnknown, phrases.CodeBriefIncidentsUnknown},
		"快照读不到":     {func(s *calmStub) { s.sigErr = broken }, model.BriefPillUnknown, phrases.CodeBriefDataUnknown},
		"数据有多新读不到":  {func(s *calmStub) { s.freshErr = broken }, model.BriefPillUnknown, phrases.CodeBriefDataUnknown},
		"集群失联":      {func(s *calmStub) { s.fresh = freshness(model.FreshnessStale, model.FreshnessStale) }, model.BriefPillLost, phrases.CodeBriefLost},
		"失联又读不到事件":  {func(s *calmStub) { s.fresh, s.ovErr = freshness(model.FreshnessStale, model.FreshnessStale), broken }, model.BriefPillLost, phrases.CodeBriefLost},
		"监控断了":      {func(s *calmStub) { s.fresh = freshness(model.FreshnessLive, model.FreshnessStale) }, model.BriefPillBlind, phrases.CodeBriefBlind},
		"监控一直没有来":   {func(s *calmStub) { s.fresh = freshness(model.FreshnessLive, model.FreshnessAbsent) }, model.BriefPillBlind, phrases.CodeBriefBlindNever},
		"存储查不了、不知道最后是什么时候": {func(s *calmStub) {
			s.fresh, s.ov.WatchedSince = freshness(model.FreshnessLive, model.FreshnessStale), &since
			s.fresh.Signals[0].LastDataAt = ""
		}, model.BriefPillBlind, phrases.CodeBriefBlindNever},
		"刚接上、监控还没来算在学": {func(s *calmStub) {
			s.fresh, s.ov.WatchedSince = freshness(model.FreshnessLive, model.FreshnessAbsent), &since
		}, model.BriefPillLearning, phrases.CodeBriefCalmLearning},
	}
	for name, c := range cases {
		s := calm()
		c.set(s)
		b := s.brief(t)
		wantTone := model.ToneWarn
		if c.pill == model.BriefPillAllClear || c.pill == model.BriefPillLearning {
			wantTone = model.ToneOK
		}
		if b.Pill != c.pill || b.Title.Code != c.title || b.Tone != wantTone {
			t.Errorf("%s：%s %s %s", name, b.Pill, b.Title.Code, b.Tone)
		}
		for _, p := range b.Body {
			if p.Code == phrases.CodeBriefScope && c.pill != model.BriefPillAllClear {
				t.Errorf("%s：不说都和平时一样", name)
			}
		}
	}
}

func TestCalm_Scope(t *testing.T) {
	s := calm()
	if p := s.brief(t).Body[0]; p.Code != phrases.CodeBriefScope || p.Params["services"] != 18 || p.Params["hosts"] != 17 || p.Params["nodes"] != 4 {
		t.Errorf("几个服务、网址、节点：%+v", p)
	}
	s.risk = &aiops.ClusterRisk{AnomalyCount: 3}
	if p := s.brief(t).Body[0]; p.Code != phrases.CodeBriefScopeExcept || p.Params["count"] != 3 {
		t.Errorf("有异常信号时说几处不一样：%+v", p)
	}
	s.risk, s.riskErr = nil, errors.New("engine down")
	if p := s.brief(t).Body[0]; p.Code != phrases.CodeBriefScopeWatched {
		t.Errorf("读不到风险时不说和平时一样：%+v", p)
	}
	s = calm()
	s.fresh = freshness(model.FreshnessLive, model.FreshnessNotInstalled)
	if p := s.brief(t).Body[0]; p.Code != phrases.CodeBriefScopeK8s || p.Params["nodes"] != 4 {
		t.Errorf("没装遥测时说只看 K8s：%+v", p)
	}
}

func kpiOf(t *testing.T, b *model.OverviewBrief, key string) model.BriefKPI {
	t.Helper()
	for _, k := range b.Calm.KPIs {
		if k.Key == key {
			return k
		}
	}
	t.Fatalf("没有 %s：%+v", key, b.Calm.KPIs)
	return model.BriefKPI{}
}

// with 前面都是 v、最后几个换成 tail
func with(v float64, tail ...float64) []*float64 {
	out := flat(minutesShown, v)
	for i := range tail {
		out[minutesShown-len(tail)+i] = &tail[i]
	}
	return out
}

func minutesTo(end time.Time) []time.Time {
	out := make([]time.Time, minutesShown)
	for i := range out {
		out[i] = end.Add(-time.Duration(minutesShown-1-i) * time.Minute)
	}
	return out
}

func TestCalm_KPIs(t *testing.T) {
	s := calm()
	s.sig.Minutes = minutesTo(briefNow)
	s.sig.RPS, s.sig.ErrorPct, s.sig.P95Ms = with(2, 2.2), with(0), with(80, 91)
	s.sig.Failed, s.sig.Requests = ptrInt(0), 660
	b := s.brief(t)
	if k := kpiOf(t, b, "rps"); *k.Value != 2.2 || k.Note.Code != phrases.CodeKPISame {
		t.Errorf("差别小写差不多：%+v", k)
	}
	if k := kpiOf(t, b, "failed"); *k.Value != 0 || k.Unit != "count" || k.Note.Code != phrases.CodeKPIFailedOf || k.Note.Params["count"] != int64(660) {
		t.Errorf("失败的请求：%+v", k)
	}
	if k := kpiOf(t, b, "p95"); *k.Value != 91 || k.Note.Code != phrases.CodeKPIHourMs || k.Note.Params["lowMs"] != 80.0 {
		t.Errorf("P95 带这一小时的范围：%+v", k)
	}
	if len(b.Calm.KPIs) != 3 {
		t.Errorf("三个数：%+v", b.Calm.KPIs)
	}

	// 涨了一大截：说变慢；耗时只分很少几档的只是估的，不说
	s.sig.P95Ms = with(80, 400)
	if k := kpiOf(t, s.brief(t), "p95"); k.Tone != model.ToneWarn {
		t.Errorf("P95 涨了：%+v", k)
	}
	s.sig.P95Estimated = true
	if k := kpiOf(t, s.brief(t), "p95"); k.Tone == model.ToneWarn || k.Note.Code != phrases.CodeKPIHourMs {
		t.Errorf("估出来的 P95 不拿来说变慢：%+v", k)
	}
	s.sig.P95Estimated = false

	// 变得多：写这一小时多在多少，不算百分比；本来就接近 0 的不比
	s.sig.RPS = with(2, 9)
	if k := kpiOf(t, s.brief(t), "rps"); k.Note.Code != phrases.CodeKPIHourRPS || k.Note.Params["low"] != 2.0 || k.Note.Params["high"] != 2.0 {
		t.Errorf("请求变多：%+v", k)
	}
	s.sig.RPS = with(0.001, 0.02)
	if k := kpiOf(t, s.brief(t), "rps"); k.Note.Code != phrases.CodeKPISame {
		t.Errorf("接近 0：%+v", k)
	}
	// 点太少：不比
	s.sig.P95Ms = make([]*float64, minutesShown)
	s.sig.P95Ms[59] = s.sig.RPS[0]
	if k := kpiOf(t, s.brief(t), "p95"); k.Note.Code != phrases.CodeKPITooShort {
		t.Errorf("点太少：%+v", k)
	}
	s.sig = &model.OverviewSignals{}
	if k := kpiOf(t, s.brief(t), "rps"); k.Value != nil || k.Note.Code != phrases.CodeKPINoData {
		t.Errorf("没有数据：%+v", k)
	}
}

// minutesShown 全站的三条序列是最近 1 小时每分钟一点
const minutesShown = 60

func ptrInt(v int64) *int64 { return &v }

// 最近 7 天几起与事件汇总同一个数；事件没读到时说不知道，不写成 0
func TestCalm_Last7d(t *testing.T) {
	s := calm()
	s.ov.Last7d = 25
	if got := s.brief(t).Calm.Last7d; got == nil || *got != 25 {
		t.Errorf("几起：%v", got)
	}
	s = calm()
	s.ov, s.ovErr = nil, errors.New("busy")
	if got := s.brief(t).Calm.Last7d; got != nil {
		t.Errorf("没读到：%v", *got)
	}
}

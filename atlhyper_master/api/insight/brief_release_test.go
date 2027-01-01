package insight

import (
	"errors"
	"slices"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

var (
	stWorse  = model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceReleaseWorse}
	stUnsure = model.ViewStatus{Tone: model.ToneUnknown, Code: model.ServiceUnknown}
)

func fineRow(name string) model.ServiceRow {
	return model.ServiceRow{Name: name, Namespace: "shop", Traced: true, RPS: 1, P95Ms: 40, Status: stOK}
}

func worseRow(name string, worse ...model.ReleaseWorseMetric) model.ServiceRow {
	o := outcome(model.ReleaseStillWorse, worse...)
	o.Name = name
	return model.ServiceRow{Name: name, Namespace: "shop", Traced: true, RPS: 1, P95Ms: 193, Status: stWorse, Release: o}
}

func unsureRow(name string) model.ServiceRow {
	return model.ServiceRow{Name: name, Namespace: "shop", Traced: true, RPS: 1, P95Ms: 40, Status: stUnsure}
}

func bodyCodes(b *model.OverviewBrief) []string {
	out := []string{}
	for _, p := range b.Body {
		out = append(out, p.Code)
	}
	return out
}

// 最上面那几句：发布之后变差的点名、说见下面；下面列在最前，写从多少到多少
func TestCalmBrief_NamesWorseReleases(t *testing.T) {
	s := calm()
	s.services = []model.ServiceRow{worseRow("checkout", slowerP95), fineRow("web"), fineRow("api")}
	b := s.brief(t)
	if got := bodyCodes(b); !slices.Equal(got, []string{phrases.CodeBriefReleaseSlower, phrases.CodeBriefScopeBut}) || b.Body[0].Params["name"] != "checkout" || b.Body[1].Params["services"] != 3 {
		t.Errorf("点名变慢的那个：%v %+v", got, b.Body)
	}
	if b.Pill != model.BriefPillAllClear || b.Tone != model.ToneOK {
		t.Errorf("还没到报警的程度，仍是没有出事：%s %s", b.Pill, b.Tone)
	}
	items := b.Calm.Watch.Items
	if len(items) != 1 || items[0].Type != "service" || items[0].Name != "checkout" || len(items[0].Notes) != 1 {
		t.Fatalf("值得看一眼：%+v", items)
	}
	if n := items[0].Notes[0]; n.Code != phrases.CodeWatchReleaseSlower || n.Params["at"] != releasedAt || n.Params["beforeMs"] != 52.0 || n.Params["afterMs"] != 193.0 || n.Params["metric"] != "P95" {
		t.Errorf("写什么时候发布、从多少到多少：%+v", n)
	}

	s.services = []model.ServiceRow{worseRow("checkout", moreErrs)}
	if b := s.brief(t); b.Body[0].Code != phrases.CodeBriefReleaseErrors || b.Calm.Watch.Items[0].Notes[0].Code != phrases.CodeWatchReleaseErrors {
		t.Errorf("错误变多：%+v %+v", b.Body, b.Calm.Watch.Items)
	}
	was := 20.0
	s.services = []model.ServiceRow{worseRow("checkout", model.ReleaseWorseMetric{Kind: model.ReleaseWorseGone, Metric: "perMinute", Before: &was, After: 0.3, Minutes: 30})}
	if b := s.brief(t); b.Body[0].Code != phrases.CodeBriefReleaseGone || b.Calm.Watch.Items[0].Notes[0].Code != phrases.CodeWatchReleaseGone || b.Calm.Watch.Items[0].Notes[0].Params["beforePerMin"] != 20.0 {
		t.Errorf("请求几乎没了：%+v %+v", b.Body, b.Calm.Watch.Items)
	}
	s.services = []model.ServiceRow{worseRow("checkout", slowerP95), worseRow("cart", moreErrs), worseRow("web", slowerP95)}
	if b := s.brief(t); b.Body[0].Code != phrases.CodeBriefReleaseWorse || b.Body[0].Params["name"] != "checkout" || b.Body[0].Params["count"] != 3 || len(b.Calm.Watch.Items) != 3 {
		t.Errorf("好几个：先点一个，写几个：%+v", b.Body)
	}
}

// 发布之后变差的排在别的异常信号前面，同一个服务合成一条
func TestCalmBrief_WorseReleaseBeforeAnomalies(t *testing.T) {
	s := calm()
	s.services = []model.ServiceRow{worseRow("checkout", slowerP95), fineRow("web")}
	s.risk = &aiops.ClusterRisk{AnomalyCount: 2, Anomalies: []*aiops.EntityRisk{
		anomaly("node", "", "node-1", "disk_pressure"), anomaly("service", "shop", "checkout", aiops.MetricAPMHighP99Latency)}}
	b := s.brief(t)
	if got := bodyCodes(b); !slices.Equal(got, []string{phrases.CodeBriefScopeExcept, phrases.CodeBriefReleaseSlower}) {
		t.Errorf("%v", got)
	}
	if items := b.Calm.Watch.Items; len(items) != 2 || items[0].Name != "checkout" || len(items[0].Notes) != 2 || items[0].Notes[0].Code != phrases.CodeWatchReleaseSlower {
		t.Errorf("%+v", items)
	}
}

// 几个正常、几个还说不准：总览最上面、服务页那句、清单的个数是同一个数；有还说不准的，不说都和平时一样、都正常
func TestServiceCounts_ThreePlacesAgree(t *testing.T) {
	rows := []model.ServiceRow{fineRow("web"), fineRow("api"), unsureRow("renamed")}
	h := model.ServiceHealthOf(rows)
	if h != (model.ServiceHealth{OK: 2, Unknown: 1}) {
		t.Fatalf("%+v", h)
	}
	s := calm()
	s.services = rows
	b := s.brief(t)
	if got := bodyCodes(b); !slices.Equal(got, []string{phrases.CodeBriefUnsure, phrases.CodeBriefScopeBut}) || b.Body[1].Params["services"] != 3 || b.Body[0].Params["count"] != h.Unknown {
		t.Errorf("总览：%+v", b.Body)
	}
	page := servicesOf(rows)
	if page.Headline.Code != phrases.CodeServicesOKSome || page.Headline.Params["ok"] != h.OK || page.Detail[0].Code != phrases.CodeServicesUnsure || page.Detail[0].Params["count"] != h.Unknown {
		t.Errorf("服务页：%+v %+v", page.Headline, page.Detail)
	}
	// 有不正常的：其余几个正常只数正常的，说不准的另写
	rows = append([]model.ServiceRow{worseRow("checkout", slowerP95)}, rows...)
	page = servicesOf(rows)
	codes := codesOf(page)
	if !slices.Equal(codes, []string{phrases.CodeServicesUnhealthy, phrases.CodeServiceReleaseSlower, phrases.CodeServicesOthersOK, phrases.CodeServicesUnsure}) || page.Detail[1].Params["count"] != 2 || page.Headline.Params["bad"] != 1 {
		t.Errorf("服务页（有变差的）：%v %+v", codes, page.Detail)
	}
	// 一个都说不准
	rows = []model.ServiceRow{unsureRow("a"), unsureRow("b")}
	if page := servicesOf(rows); page.Headline.Code != phrases.CodeServicesUnsure || page.Tone != model.ToneUnknown {
		t.Errorf("都说不准：%+v", page.Headline)
	}
	// 都正常：照旧
	rows = []model.ServiceRow{fineRow("web")}
	if page := servicesOf(rows); page.Headline.Code != phrases.CodeServicesOK {
		t.Errorf("都正常：%+v", page.Headline)
	}
}

// 服务清单没读到：不说都和平时一样，写明没取到
func TestCalmBrief_ServicesUnread(t *testing.T) {
	s := calm()
	s.servicesErr = errors.New("db down")
	b := s.brief(t)
	if !slices.Contains(b.Unavailable, model.BriefPartServices) || !slices.Contains(b.Calm.Watch.Missing, model.BriefPartServices) || b.Body[0].Code != phrases.CodeBriefScopeWatched {
		t.Errorf("%v %v %+v", b.Unavailable, b.Calm.Watch.Missing, b.Body)
	}
}

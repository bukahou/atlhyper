package insight

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
)

const releasedAt = "2026-12-25T01:31:00Z"

// released 最近一次发布：前后两段的数、判了的几项、现在怎么样
func released(before, after model.ReleaseWindow, now string, worse ...model.ReleaseVerdictMetric) *model.LatestRelease {
	status := model.ReleaseVerdictNormal
	if len(worse) > 0 {
		status = model.ReleaseVerdictWorse
	}
	return &model.LatestRelease{Now: now, ServiceRelease: model.ServiceRelease{At: releasedAt, Compare: &model.ReleaseCompare{
		Status: model.ReleaseCompareOK, Before: &before, After: &after, Verdict: &model.ReleaseVerdict{Status: status, Metrics: worse}}}}
}

func has(codes []string, want string) bool {
	for _, c := range codes {
		if c == want {
			return true
		}
	}
	return false
}

// 下面的发布卡片说变坏了，顶上那句就不说正常
func TestServiceInsight_ReleaseWorse(t *testing.T) {
	d := &model.ServiceDetailView{
		Service:    model.ServiceRow{Traced: true, P95Ms: 75, Status: stOK},
		Operations: []model.ServiceOperation{{Name: "POST /checkout", P95Ms: 410}},
	}
	slowP99 := model.ReleaseVerdictMetric{Metric: "p99Ms", After: 900, High: 400, Worse: true}
	before, after := model.ReleaseWindow{From: "2026-12-25T01:01:00Z", To: releasedAt, Requests: 900, P95Ms: 52, P99Ms: 300}, model.ReleaseWindow{Requests: 800, P95Ms: 193, P99Ms: 900, ErrorPct: 4}

	x := serviceInsight(d, released(before, after, model.ReleaseStillWorse, slowP99))
	if x.Headline.Code != CodeServiceReleaseSlower || x.Tone != model.ToneWarn {
		t.Fatalf("%s %v", x.Tone, codesOf(x))
	}
	if p := x.Headline.Params; p["metric"] != "P95" || p["beforeMs"] != 52.0 || p["afterMs"] != 193.0 || p["minutes"] != 30 || p["at"] != releasedAt {
		t.Errorf("%+v", p)
	}
	if has(codesOf(x), CodeServiceOK) || has(codesOf(x), CodeServiceSlowestOp) {
		t.Errorf("变坏时不说正常时才说的话：%v", codesOf(x))
	}

	// P95 没变、只有 P99 变了：说 P99
	flat := after
	flat.P95Ms = 50
	if p := serviceInsight(d, released(before, flat, model.ReleaseStillWorse, slowP99)).Headline.Params; p["metric"] != "P99" || p["beforeMs"] != 300.0 || p["afterMs"] != 900.0 {
		t.Errorf("只有 P99 变了：%+v", p)
	}
	// 发布前没有请求：没有「从多少」，拿平时的上沿说
	if h := serviceInsight(d, released(model.ReleaseWindow{}, after, model.ReleaseStillWorse, slowP99)).Headline; h.Code != CodeServiceReleaseSlowerUsual || h.Params["usualMs"] != 400.0 {
		t.Errorf("发布前没有请求：%+v", h)
	}
	// 错误变多：错误在前，变慢补在后面
	x = serviceInsight(d, released(before, after, model.ReleaseStillWorse, model.ReleaseVerdictMetric{Metric: "errorPct", After: 4, High: 1, Worse: true}, slowP99))
	if codes := codesOf(x); codes[0] != CodeServiceReleaseErrors || codes[1] != CodeServiceReleaseSlower || x.Headline.Params["afterPct"] != 4.0 {
		t.Errorf("错误与变慢都有：%v", codes)
	}
}

// 已经在变慢、或有没好的事件时，标题还是那句，发布补在后面；回到平时的范围了，正常照说，另说一句变坏过；没查到要说
func TestServiceInsight_ReleaseBesideStatus(t *testing.T) {
	slowP99 := model.ReleaseVerdictMetric{Metric: "p99Ms", After: 900, High: 400, Worse: true}
	before, after := model.ReleaseWindow{Requests: 900, P95Ms: 52, P99Ms: 300}, model.ReleaseWindow{Requests: 800, P95Ms: 193, P99Ms: 900}
	detail := func(st model.ViewStatus, incident string) *model.ServiceDetailView {
		return &model.ServiceDetailView{Service: model.ServiceRow{Traced: true, P95Ms: 75, Status: st, IncidentID: incident}}
	}
	if c := codesOf(serviceInsight(detail(stSlow, ""), released(before, after, model.ReleaseStillWorse, slowP99))); c[0] != CodeServiceSlow || c[1] != CodeServiceReleaseSlower {
		t.Errorf("变慢：%v", c)
	}
	open := serviceInsight(detail(model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceOpenIncident}, "inc-9"), nil)
	if open.Headline.Code != CodeServiceOpenIncident || len(open.Actions) != 1 || open.Actions[0].Target.Ref != "inc-9" {
		t.Errorf("还没好：%+v", open)
	}
	if x := serviceInsight(detail(stOK, ""), released(before, after, model.ReleaseRecovered, slowP99)); x.Tone != model.ToneOK || !has(codesOf(x)[1:], CodeServiceReleaseRecovered) || x.Headline.Code != CodeServiceOK {
		t.Errorf("回来了：%s %v", x.Tone, codesOf(x))
	}
	if c := codesOf(serviceInsight(detail(stOK, ""), released(before, after, "", slowP99))); c[0] != CodeServiceReleaseSlower {
		t.Errorf("现在的请求太少说不出回没回来：照旧说变坏：%v", c)
	}
	unread := &model.LatestRelease{ServiceRelease: model.ServiceRelease{At: releasedAt, Compare: &model.ReleaseCompare{Status: model.ReleaseCompareFailed}}}
	if c := codesOf(serviceInsight(detail(stOK, ""), unread)); !has(c, CodeServiceReleaseUnread) {
		t.Errorf("没查到：%v", c)
	}
	if c := codesOf(serviceInsight(detail(stOK, ""), released(before, after, ""))); len(c) != 1 {
		t.Errorf("没有变坏：不多说：%v", c)
	}
}

type fakeReleases struct {
	got      *model.LatestRelease
	err      error
	from, to time.Time
	name     string
}

func (f *fakeReleases) LatestRelease(_ context.Context, _, ns, name string, from, to time.Time) (*model.LatestRelease, error) {
	f.from, f.to, f.name = from, to, ns+"/"+name
	return f.got, f.err
}

// 发布按页面的时间窗、按认到的链路名取（与发布卡片同一次请求）；读失败写没查到；没有请求的服务不查
func TestBuildService_ReadsLatestRelease(t *testing.T) {
	now := time.Date(2026, 12, 25, 2, 0, 0, 0, time.UTC)
	src := &fakeServicesSource{det: &model.ServiceDetailView{Service: model.ServiceRow{Name: "checkout", Namespace: "shop", Traced: true, Status: stOK}}}
	rel := &fakeReleases{err: errors.New("agent down")}
	x, err := buildService(context.Background(), src, rel, Request{ClusterID: "c1", Key: "shop/checkout-svc", From: now.Add(-time.Hour), To: now})
	if err != nil || !has(codesOf(x), CodeServiceReleaseUnread) {
		t.Errorf("%v %v", codesOf(x), err)
	}
	if rel.name != "shop/checkout" || !rel.from.Equal(now.Add(-time.Hour)) || !rel.to.Equal(now) {
		t.Errorf("%s %s %s", rel.name, rel.from, rel.to)
	}
	src.det = &model.ServiceDetailView{SeenInTraces: true}
	idle := &fakeReleases{}
	if _, err := buildService(context.Background(), src, idle, Request{ClusterID: "c1", Key: "shop/idle"}); err != nil || idle.name != "" {
		t.Errorf("没有请求时不查发布：%q %v", idle.name, err)
	}
}

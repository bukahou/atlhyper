package insight

import (
	"testing"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

const releasedAt = "2026-12-25T01:31:00Z"

func f64(v float64) *float64 { return &v }

// slowerBy 发布之后变慢：P95 从多少到多少
var (
	slowerP95 = model.ReleaseWorseMetric{Kind: model.ReleaseWorseSlower, Metric: "p95Ms", Before: f64(52), After: 193, Minutes: 30}
	moreErrs  = model.ReleaseWorseMetric{Kind: model.ReleaseWorseErrors, Metric: "errorPct", Before: f64(0), After: 4, Usual: f64(1), Minutes: 30}
)

func outcome(state string, worse ...model.ReleaseWorseMetric) *model.ReleaseOutcome {
	return &model.ReleaseOutcome{Name: "checkout", At: releasedAt, State: state, Worse: worse}
}

func has(codes []string, want string) bool {
	for _, c := range codes {
		if c == want {
			return true
		}
	}
	return false
}

// 发布之后变差了、还没好：顶上那句不说正常
func TestServiceInsight_ReleaseWorse(t *testing.T) {
	d := &model.ServiceDetailView{
		Service:    model.ServiceRow{Traced: true, P95Ms: 75, Status: model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceReleaseWorse}},
		Operations: []model.ServiceOperation{{Name: "POST /checkout", P95Ms: 410}},
		Release:    outcome(model.ReleaseStillWorse, slowerP95),
	}
	x := serviceInsight(d)
	if x.Headline.Code != phrases.CodeServiceReleaseSlower || x.Tone != model.ToneWarn {
		t.Fatalf("%s %v", x.Tone, codesOf(x))
	}
	if p := x.Headline.Params; p["metric"] != "P95" || p["beforeMs"] != 52.0 || p["afterMs"] != 193.0 || p["minutes"] != 30 || p["at"] != releasedAt {
		t.Errorf("%+v", p)
	}
	if has(codesOf(x), phrases.CodeServiceOK) || has(codesOf(x), phrases.CodeServiceSlowestOp) {
		t.Errorf("变差时不说正常时才说的话：%v", codesOf(x))
	}
	// 发布前没有请求：没有「从多少」，拿平时的上沿说
	d.Release = outcome(model.ReleaseStillWorse, model.ReleaseWorseMetric{Kind: model.ReleaseWorseSlower, Metric: "p99Ms", After: 900, Usual: f64(400)})
	if h := serviceInsight(d).Headline; h.Code != phrases.CodeServiceReleaseSlowerUsual || h.Params["usualMs"] != 400.0 || h.Params["afterMs"] != 900.0 {
		t.Errorf("发布前没有请求：%+v", h)
	}
	// 错误与变慢都有：错误在前，变慢补在后面
	d.Release = outcome(model.ReleaseStillWorse, moreErrs, slowerP95)
	if x := serviceInsight(d); codesOf(x)[0] != phrases.CodeServiceReleaseErrors || codesOf(x)[1] != phrases.CodeServiceReleaseSlower || x.Headline.Params["afterPct"] != 4.0 || x.Headline.Params["usualPct"] != 1.0 {
		t.Errorf("错误与变慢都有：%v", codesOf(x))
	}
}

// 已经在变慢、或有没好的事件时，标题还是那句，发布补在后面；别的情形正常照说，另补一句
func TestServiceInsight_ReleaseBesideStatus(t *testing.T) {
	detail := func(st model.ViewStatus, incident string, o *model.ReleaseOutcome) *model.ServiceDetailView {
		return &model.ServiceDetailView{Service: model.ServiceRow{Traced: true, P95Ms: 75, Status: st, IncidentID: incident}, Release: o}
	}
	if c := codesOf(serviceInsight(detail(stSlow, "", outcome(model.ReleaseStillWorse, slowerP95)))); c[0] != phrases.CodeServiceSlow || c[1] != phrases.CodeServiceReleaseSlower {
		t.Errorf("变慢：%v", c)
	}
	open := serviceInsight(detail(model.ViewStatus{Tone: model.ToneWarn, Code: model.ServiceOpenIncident}, "inc-9", nil))
	if open.Headline.Code != phrases.CodeServiceOpenIncident || len(open.Actions) != 1 || open.Actions[0].Target.Ref != "inc-9" {
		t.Errorf("还没好：%+v", open)
	}
	for state, want := range map[string]string{model.ReleaseWatching: phrases.CodeServiceReleaseWatching, model.ReleaseRecovered: phrases.CodeServiceReleaseRecovered,
		model.ReleaseUnclear: phrases.CodeServiceReleaseUnclear, model.ReleaseUnread: phrases.CodeServiceReleaseUnread} {
		if x := serviceInsight(detail(stOK, "", outcome(state, slowerP95))); x.Tone != model.ToneOK || x.Headline.Code != phrases.CodeServiceOK || !has(codesOf(x)[1:], want) {
			t.Errorf("%s：%s %v", state, x.Tone, codesOf(x))
		}
	}
	// 发布前就在变差的：眼下不正常时说明不是那次发布带来的；眼下正常时不补（不自相矛盾）；之后好了的都说
	if c := codesOf(serviceInsight(detail(stSlow, "", outcome(model.ReleaseAlreadyWorse, slowerP95)))); c[0] != phrases.CodeServiceSlow || !has(c, phrases.CodeServiceReleaseAlready) || has(c, phrases.CodeServiceReleaseSlower) {
		t.Errorf("发布前就在变差：%v", c)
	}
	if c := codesOf(serviceInsight(detail(stOK, "", outcome(model.ReleaseAlreadyWorse, slowerP95)))); len(c) != 1 {
		t.Errorf("眼下正常：%v", c)
	}
	if c := codesOf(serviceInsight(detail(stOK, "", outcome(model.ReleaseAlreadyRecovered, slowerP95)))); !has(c, phrases.CodeServiceReleaseFixed) {
		t.Errorf("之后好了：%v", c)
	}
	for _, state := range []string{model.ReleaseFine, model.ReleaseFineSoFar, model.ReleaseBlip, model.ReleaseFewAfterSwitch, model.ReleaseFewSamples, model.ReleaseNoBaseline, model.ReleaseReplaced} {
		if c := codesOf(serviceInsight(detail(stOK, "", outcome(state)))); len(c) != 1 {
			t.Errorf("%s：不多说：%v", state, c)
		}
	}
}

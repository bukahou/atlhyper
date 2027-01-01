package insight

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
)

type fakeErrors struct {
	list *model.ErrorGroupList
	err  error
	gotL errorgroups.ListQuery
}

func (f *fakeErrors) List(_ context.Context, q errorgroups.ListQuery) (*model.ErrorGroupList, error) {
	f.gotL = q
	return f.list, f.err
}

func codesOf(x *model.Insight) []string {
	out := []string{x.Headline.Code}
	for _, d := range x.Detail {
		out = append(out, d.Code)
	}
	return out
}

func TestErrorsInsight(t *testing.T) {
	rules := model.ErrorGroupRules{QuietHours: 24, RisingFactor: 3, BaselineDays: 7, RisingApplies: true}
	calm := &model.ErrorGroupList{Rules: rules, Summary: model.ErrorGroupSummary{Kinds: 2, Occurrences: 5, TopService: "catalog", TopServiceCount: 4, TopServicePct: 80, ByState: model.ErrorStateCounts{Ongoing: 2},
		ByClass: model.ErrorClassCounts{Server: model.ErrorClassCount{Kinds: 2, Occurrences: 5, ByState: model.ErrorStateCounts{Ongoing: 2}}}},
		Items: []model.ErrorGroupItem{{Fingerprint: "aaaaaaaaaaaaaaaa", State: model.ErrorStateOngoing}}}
	x := errorsInsight(calm, "")
	if got := codesOf(x); len(got) != 3 || got[0] != phrases.CodeErrorsSome || got[1] != phrases.CodeErrorsCalm || got[2] != phrases.CodeErrorsTop || x.Tone != model.ToneOK {
		t.Errorf("平静：%v %s", got, x.Tone)
	}
	if x.Detail[1].Params["pct"] != 80.0 || len(x.Actions) != 1 || x.Actions[0].Code != phrases.ActionViewError || x.Actions[0].Target.Ref != "aaaaaaaaaaaaaaaa" {
		t.Errorf("出现最多的服务占比与按钮：%+v %+v", x.Detail[1], x.Actions)
	}

	hot := &model.ErrorGroupList{Rules: rules, Summary: model.ErrorGroupSummary{Kinds: 5, Occurrences: 186, TopService: "checkout", TopServiceCount: 173, ByState: model.ErrorStateCounts{Back: 3, Rising: 1, Ongoing: 1},
		ByClass: model.ErrorClassCounts{Server: model.ErrorClassCount{Kinds: 5, Occurrences: 186, ByState: model.ErrorStateCounts{Back: 3, Rising: 1, Ongoing: 1}}}},
		Items: []model.ErrorGroupItem{{Fingerprint: "bbbbbbbbbbbbbbbb", State: model.ErrorStateBack, IncidentID: "inc-9"}}}
	x = errorsInsight(hot, "")
	if got := codesOf(x); len(got) != 4 || got[1] != phrases.CodeErrorsBack || got[2] != phrases.CodeErrorsRising || x.Tone != model.ToneWarn {
		t.Errorf("出事：%v %s", got, x.Tone)
	}
	if x.Actions[0].Code != phrases.ActionViewIncident || x.Actions[0].Target.Ref != "inc-9" {
		t.Errorf("又出现的那一种同时有事件：去事件：%+v", x.Actions)
	}

	// 超过一天的范围不比同一时段：不说「次数和平时差不多」
	week := *calm
	week.Rules.RisingApplies = false
	if got := codesOf(errorsInsight(&week, "")); got[1] != phrases.CodeErrorsOld {
		t.Errorf("看 7 天、都是老问题：%v", got)
	}

	if x := errorsInsight(&model.ErrorGroupList{}, ""); x.Headline.Code != phrases.CodeErrorsNone || len(x.Actions) != 0 {
		t.Errorf("没有错误：%+v", x)
	}

	// 调用方的问题（4xx、被退回）新出现、变多都不算出事：语气不变；几种新出现与筛选、卡片同一个数，写明其中几种是调用方的；按钮去服务端的那一种
	clientOnly := &model.ErrorGroupList{Rules: rules,
		Summary: model.ErrorGroupSummary{Kinds: 3, Occurrences: 940, TopService: "gateway", TopServiceCount: 930, TopServicePct: 98.9,
			ByState: model.ErrorStateCounts{New: 1, Rising: 1, Ongoing: 1},
			ByClass: model.ErrorClassCounts{
				Server: model.ErrorClassCount{Kinds: 1, Occurrences: 10, ByState: model.ErrorStateCounts{Ongoing: 1}},
				Client: model.ErrorClassCount{Kinds: 2, Occurrences: 930, ByState: model.ErrorStateCounts{New: 1, Rising: 1}},
			}},
		Items: []model.ErrorGroupItem{
			{Fingerprint: "cccccccccccccccc", Class: model.ErrorClassClient, State: model.ErrorStateNew, IncidentID: "inc-4xx"},
			{Fingerprint: "dddddddddddddddd", Class: model.ErrorClassServer, State: model.ErrorStateOngoing},
		}}
	x = errorsInsight(clientOnly, "")
	got := codesOf(x)
	if x.Tone != model.ToneOK || len(got) != 5 || got[1] != phrases.CodeErrorsFreshClient || got[2] != phrases.CodeErrorsRising || got[3] != phrases.CodeErrorsClient || got[4] != phrases.CodeErrorsTop {
		t.Errorf("只有调用方的问题在变：%v %s", got, x.Tone)
	}
	if x.Detail[0].Params["n"] != 1 || x.Detail[0].Params["client"] != 1 {
		t.Errorf("与筛选、卡片同一个数：%+v", x.Detail[0].Params)
	}
	if x.Detail[2].Params["kinds"] != 2 || x.Detail[2].Params["occurrences"] != int64(930) {
		t.Errorf("调用方的问题几种、几次：%+v", x.Detail[2].Params)
	}
	if len(x.Actions) != 1 || x.Actions[0].Target.Ref != "dddddddddddddddd" {
		t.Errorf("按钮去服务端的那一种：%+v", x.Actions)
	}
}

// 选了一类时结论只说这一类（与下面四个数、列表同一个范围）：服务端的不提调用方的问题；调用方的语气不变
func TestErrorsInsight_OneClass(t *testing.T) {
	rules := model.ErrorGroupRules{QuietHours: 24, RisingFactor: 3, BaselineDays: 7, RisingApplies: true}
	byClass := model.ErrorClassCounts{
		Server: model.ErrorClassCount{Kinds: 1, Occurrences: 10, ByState: model.ErrorStateCounts{New: 1}},
		Client: model.ErrorClassCount{Kinds: 3, Occurrences: 5, ByState: model.ErrorStateCounts{Ongoing: 3}},
	}
	server := &model.ErrorGroupList{Rules: rules, Summary: model.ErrorGroupSummary{Kinds: 1, Occurrences: 10, ByClass: byClass, ByState: model.ErrorStateCounts{New: 1}},
		Items: []model.ErrorGroupItem{{Fingerprint: "eeeeeeeeeeeeeeee", Class: model.ErrorClassServer, State: model.ErrorStateNew}}}
	x := errorsInsight(server, model.ErrorClassServer)
	if got := codesOf(x); len(got) != 2 || got[0] != phrases.CodeErrorsSome || got[1] != phrases.CodeErrorsFresh || x.Tone != model.ToneWarn {
		t.Errorf("只看服务端的：%v %s", got, x.Tone)
	}
	client := &model.ErrorGroupList{Rules: rules, Summary: model.ErrorGroupSummary{Kinds: 3, Occurrences: 5, ByClass: byClass, ByState: model.ErrorStateCounts{Ongoing: 3}},
		Items: []model.ErrorGroupItem{{Fingerprint: "ffffffffffffffff", Class: model.ErrorClassClient, State: model.ErrorStateOngoing}}}
	x = errorsInsight(client, model.ErrorClassClient)
	if got := codesOf(x); len(got) != 2 || got[0] != phrases.CodeErrorsSome || got[1] != phrases.CodeErrorsClient || x.Tone != model.ToneOK {
		t.Errorf("只看调用方的：%v %s", got, x.Tone)
	}
	if x.Headline.Params["kinds"] != 3 || x.Detail[0].Params["kinds"] != 3 {
		t.Errorf("几种按这一类：%+v %+v", x.Headline.Params, x.Detail[0].Params)
	}
}

func TestBuildErrorInsights(t *testing.T) {
	now := time.Date(2026, 12, 1, 3, 0, 17, 0, time.UTC)
	f := &fakeErrors{list: &model.ErrorGroupList{}}
	ctx := context.Background()
	if _, err := buildErrors(ctx, f, Request{ClusterID: "c1", From: now.Add(-time.Hour), To: now}); err != nil {
		t.Fatal(err)
	}
	if !f.gotL.To.Equal(time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)) || f.gotL.To.Sub(f.gotL.From) != time.Hour || f.gotL.CanReadContent {
		t.Errorf("与错误页同一个对齐、不要内容：%+v", f.gotL)
	}
	if _, err := buildErrors(ctx, f, Request{ClusterID: "c1", From: now.Add(-30 * 24 * time.Hour), To: now}); err != nil || f.gotL.To.Sub(f.gotL.From) != 7*24*time.Hour {
		t.Errorf("最多 7 天：%v %+v", err, f.gotL)
	}
	if _, err := buildErrors(ctx, f, Request{ClusterID: "c1", From: now.Add(-time.Hour), To: now, Service: "web", ErrorClass: model.ErrorClassServer}); err != nil ||
		f.gotL.Service != "web" || f.gotL.Class != model.ErrorClassServer {
		t.Errorf("与页面同样按服务、类别筛：%v %+v", err, f.gotL)
	}
	if _, err := buildErrors(ctx, f, Request{ClusterID: "c1", From: now.Add(-time.Hour), To: now, ErrorClass: "nope"}); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("不认识的类别：%v", err)
	}
}

// 错误页的结论与四个数、列表同一个范围：环境筛选、按（命名空间，服务名）筛也跟上
func TestBuildErrorInsights_EnvAndNamespace(t *testing.T) {
	now := time.Date(2026, 12, 1, 3, 0, 17, 0, time.UTC)
	f := &fakeErrors{list: &model.ErrorGroupList{}}
	env, ns := "dev", "shop"
	if _, err := buildErrors(context.Background(), f, Request{ClusterID: "c1", From: now.Add(-time.Hour), To: now, Service: "web", Namespace: &ns, Env: &env}); err != nil {
		t.Fatal(err)
	}
	if f.gotL.Env == nil || *f.gotL.Env != "dev" || f.gotL.Namespace == nil || *f.gotL.Namespace != "shop" {
		t.Errorf("环境与命名空间：%+v", f.gotL)
	}
	if _, err := buildErrors(context.Background(), f, Request{ClusterID: "c1", From: now.Add(-time.Hour), To: now}); err != nil || f.gotL.Env != nil || f.gotL.Namespace != nil {
		t.Errorf("没选时不筛（与以前一样）：%v %+v", err, f.gotL)
	}
}

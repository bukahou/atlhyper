package insight

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/errorgroups"
	"AtlHyper/atlhyper_master_v2/model"
)

type fakeErrors struct {
	list   *model.ErrorGroupList
	detail *model.ErrorGroupDetail
	err    error
	gotL   errorgroups.ListQuery
	gotD   errorgroups.DetailQuery
}

func (f *fakeErrors) List(_ context.Context, q errorgroups.ListQuery) (*model.ErrorGroupList, error) {
	f.gotL = q
	return f.list, f.err
}
func (f *fakeErrors) Detail(_ context.Context, q errorgroups.DetailQuery) (*model.ErrorGroupDetail, error) {
	f.gotD = q
	return f.detail, f.err
}

type fakeSubjects map[string]string

func (f fakeSubjects) IncidentSubjectName(_ context.Context, id string) string { return f[id] }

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
	if got := codesOf(x); len(got) != 3 || got[0] != CodeErrorsSome || got[1] != CodeErrorsCalm || got[2] != CodeErrorsTop || x.Tone != model.ToneOK {
		t.Errorf("平静：%v %s", got, x.Tone)
	}
	if x.Detail[1].Params["pct"] != 80.0 || len(x.Actions) != 1 || x.Actions[0].Code != ActionViewError || x.Actions[0].Target.Ref != "aaaaaaaaaaaaaaaa" {
		t.Errorf("出现最多的服务占比与按钮：%+v %+v", x.Detail[1], x.Actions)
	}

	hot := &model.ErrorGroupList{Rules: rules, Summary: model.ErrorGroupSummary{Kinds: 5, Occurrences: 186, TopService: "checkout", TopServiceCount: 173, ByState: model.ErrorStateCounts{Back: 3, Rising: 1, Ongoing: 1},
		ByClass: model.ErrorClassCounts{Server: model.ErrorClassCount{Kinds: 5, Occurrences: 186, ByState: model.ErrorStateCounts{Back: 3, Rising: 1, Ongoing: 1}}}},
		Items: []model.ErrorGroupItem{{Fingerprint: "bbbbbbbbbbbbbbbb", State: model.ErrorStateBack, IncidentID: "inc-9"}}}
	x = errorsInsight(hot, "")
	if got := codesOf(x); len(got) != 4 || got[1] != CodeErrorsBack || got[2] != CodeErrorsRising || x.Tone != model.ToneWarn {
		t.Errorf("出事：%v %s", got, x.Tone)
	}
	if x.Actions[0].Code != ActionViewIncident || x.Actions[0].Target.Ref != "inc-9" {
		t.Errorf("又出现的那一种同时有事件：去事件：%+v", x.Actions)
	}

	if x := errorsInsight(&model.ErrorGroupList{}, ""); x.Headline.Code != CodeErrorsNone || len(x.Actions) != 0 {
		t.Errorf("没有错误：%+v", x)
	}

	// 调用方的问题（4xx、被退回）新出现、变多都不算出事：语气不变、不说「新出现」，另起一句说明有几种、几次；按钮去服务端的那一种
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
	if x.Tone != model.ToneOK || len(got) != 4 || got[1] != CodeErrorsCalm || got[2] != CodeErrorsClient || got[3] != CodeErrorsTop {
		t.Errorf("只有调用方的问题在变：%v %s", got, x.Tone)
	}
	if x.Detail[1].Params["kinds"] != 2 || x.Detail[1].Params["occurrences"] != int64(930) {
		t.Errorf("调用方的问题几种、几次：%+v", x.Detail[1].Params)
	}
	if len(x.Actions) != 1 || x.Actions[0].Target.Ref != "dddddddddddddddd" {
		t.Errorf("按钮去服务端的那一种：%+v", x.Actions)
	}
}

// 选了一类时结论只说这一类（与下面四个数、列表同一个范围）：服务端的不提调用方的问题；调用方的不说新出现 / 又出现 / 变多
func TestErrorsInsight_OneClass(t *testing.T) {
	rules := model.ErrorGroupRules{QuietHours: 24, RisingFactor: 3, BaselineDays: 7, RisingApplies: true}
	byClass := model.ErrorClassCounts{
		Server: model.ErrorClassCount{Kinds: 1, Occurrences: 10, ByState: model.ErrorStateCounts{New: 1}},
		Client: model.ErrorClassCount{Kinds: 3, Occurrences: 5, ByState: model.ErrorStateCounts{Ongoing: 3}},
	}
	server := &model.ErrorGroupList{Rules: rules, Summary: model.ErrorGroupSummary{Kinds: 1, Occurrences: 10, ByClass: byClass, ByState: model.ErrorStateCounts{New: 1}},
		Items: []model.ErrorGroupItem{{Fingerprint: "eeeeeeeeeeeeeeee", Class: model.ErrorClassServer, State: model.ErrorStateNew}}}
	x := errorsInsight(server, model.ErrorClassServer)
	if got := codesOf(x); len(got) != 2 || got[0] != CodeErrorsSome || got[1] != CodeErrorsFresh || x.Tone != model.ToneWarn {
		t.Errorf("只看服务端的：%v %s", got, x.Tone)
	}
	client := &model.ErrorGroupList{Rules: rules, Summary: model.ErrorGroupSummary{Kinds: 3, Occurrences: 5, ByClass: byClass, ByState: model.ErrorStateCounts{Ongoing: 3}},
		Items: []model.ErrorGroupItem{{Fingerprint: "ffffffffffffffff", Class: model.ErrorClassClient, State: model.ErrorStateOngoing}}}
	x = errorsInsight(client, model.ErrorClassClient)
	if got := codesOf(x); len(got) != 2 || got[0] != CodeErrorsSome || got[1] != CodeErrorsClient || x.Tone != model.ToneOK {
		t.Errorf("只看调用方的：%v %s", got, x.Tone)
	}
	if x.Headline.Params["kinds"] != 3 || x.Detail[0].Params["kinds"] != 3 {
		t.Errorf("几种按这一类：%+v %+v", x.Headline.Params, x.Detail[0].Params)
	}
}

func TestErrorInsight(t *testing.T) {
	active := &model.ErrorGroupDetail{
		Group:    model.ErrorGroupItem{Count: 142, State: model.ErrorStateBack, FirstSeen: "2026-11-12T02:40:00Z", IncidentID: "inc-1", Known: true},
		Episodes: []model.ErrorEpisodeView{{StartedAt: "2026-12-01T05:20:00Z"}, {StartedAt: "2026-11-26T10:05:00Z", EndedAt: "2026-11-26T10:22:00Z"}},
		Kills:    []model.ErrorKill{{At: "2026-12-01T05:20:30Z"}},
	}
	x := errorInsight(active, "checkout")
	got := codesOf(x)
	want := []string{CodeErrorActive, CodeErrorWithIncident, CodeErrorKills, CodeErrorEpisodes, CodeErrorKnown}
	if len(got) != len(want) || x.Tone != model.ToneCrit {
		t.Fatalf("这一回：%v %s", got, x.Tone)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("第 %d 句 %s，期望 %s", i, got[i], want[i])
		}
	}
	if x.Headline.Params["startedAt"] != "2026-12-01T05:20:00Z" || x.Actions[0].Target.Ref != "inc-1" {
		t.Errorf("开始时间取没结束的那一回：%+v", x.Headline.Params)
	}
	// 同时的事件写主体（不写编号），按钮去那起事件；主体查不到时只说「和一起事件同时」
	if p := x.Detail[0].Params; p["subject"] != "checkout" || p["incidentId"] != nil {
		t.Errorf("同时的事件写主体：%+v", p)
	}
	if y := errorInsight(active, ""); y.Detail[0].Code != CodeErrorWithIncidentUnnamed || len(y.Detail[0].Params) != 0 || y.Actions[0].Target.Ref != "inc-1" {
		t.Errorf("主体查不到：%+v %+v", y.Detail[0], y.Actions)
	}

	quiet := errorInsight(&model.ErrorGroupDetail{Group: model.ErrorGroupItem{Count: 0, LastSeen: "2026-11-26T10:22:00Z"}}, "")
	if quiet.Headline.Code != CodeErrorQuiet || quiet.Tone != model.ToneOK || quiet.Headline.Params["lastAt"] != "2026-11-26T10:22:00Z" {
		t.Errorf("没有出现：%+v", quiet)
	}
}

func TestBuildErrorInsights(t *testing.T) {
	now := time.Date(2026, 12, 1, 3, 0, 17, 0, time.UTC)
	f := &fakeErrors{list: &model.ErrorGroupList{}, detail: &model.ErrorGroupDetail{}}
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
	if _, err := buildError(ctx, f, nil, Request{ClusterID: "c1", From: now.Add(-time.Hour), To: now}); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("缺指纹：%v", err)
	}
	// 同时的事件按编号取主体
	f.detail = &model.ErrorGroupDetail{Group: model.ErrorGroupItem{Count: 1, IncidentID: "inc-7"}}
	x, err := buildError(ctx, f, fakeSubjects{"inc-7": "checkout"}, Request{ClusterID: "c1", Key: "0123456789abcdef", From: now.Add(-time.Hour), To: now})
	if err != nil || x.Detail[0].Code != CodeErrorWithIncident || x.Detail[0].Params["subject"] != "checkout" {
		t.Errorf("同时的事件写主体：%v %+v", err, x)
	}
	f.err = model.ErrErrorGroupNotFound
	if _, err := buildError(ctx, f, nil, Request{ClusterID: "c1", Key: "0123456789abcdef", From: now.Add(-time.Hour), To: now}); !errors.Is(err, ErrNotFound) {
		t.Errorf("没有这一种：%v", err)
	}
}

// 错误页的结论与四个数、列表同一个范围：环境筛选、按（命名空间，服务名）筛也跟上
func TestBuildErrorInsights_EnvAndNamespace(t *testing.T) {
	now := time.Date(2026, 12, 1, 3, 0, 17, 0, time.UTC)
	f := &fakeErrors{list: &model.ErrorGroupList{}, detail: &model.ErrorGroupDetail{}}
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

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

func codesOf(x *model.Insight) []string {
	out := []string{x.Headline.Code}
	for _, d := range x.Detail {
		out = append(out, d.Code)
	}
	return out
}

func TestErrorsInsight(t *testing.T) {
	rules := model.ErrorGroupRules{QuietHours: 24, RisingFactor: 3, BaselineDays: 7, RisingApplies: true}
	calm := &model.ErrorGroupList{Rules: rules, Summary: model.ErrorGroupSummary{Kinds: 2, Occurrences: 5, TopService: "catalog", TopServiceCount: 4, TopServicePct: 80, ByState: model.ErrorStateCounts{Ongoing: 2}},
		Items: []model.ErrorGroupItem{{Fingerprint: "aaaaaaaaaaaaaaaa", State: model.ErrorStateOngoing}}}
	x := errorsInsight(calm)
	if got := codesOf(x); len(got) != 3 || got[0] != CodeErrorsSome || got[1] != CodeErrorsCalm || got[2] != CodeErrorsTop || x.Tone != model.ToneOK {
		t.Errorf("平静：%v %s", got, x.Tone)
	}
	if x.Detail[1].Params["pct"] != 80.0 || len(x.Actions) != 1 || x.Actions[0].Code != ActionViewError || x.Actions[0].Target.Ref != "aaaaaaaaaaaaaaaa" {
		t.Errorf("出现最多的服务占比与按钮：%+v %+v", x.Detail[1], x.Actions)
	}

	hot := &model.ErrorGroupList{Rules: rules, Summary: model.ErrorGroupSummary{Kinds: 5, Occurrences: 186, TopService: "checkout", TopServiceCount: 173, ByState: model.ErrorStateCounts{Back: 3, Rising: 1, Ongoing: 1}},
		Items: []model.ErrorGroupItem{{Fingerprint: "bbbbbbbbbbbbbbbb", State: model.ErrorStateBack, IncidentID: "inc-9"}}}
	x = errorsInsight(hot)
	if got := codesOf(x); len(got) != 4 || got[1] != CodeErrorsBack || got[2] != CodeErrorsRising || x.Tone != model.ToneWarn {
		t.Errorf("出事：%v %s", got, x.Tone)
	}
	if x.Actions[0].Code != ActionViewIncident || x.Actions[0].Target.Ref != "inc-9" {
		t.Errorf("又出现的那一种同时有事件：去事件：%+v", x.Actions)
	}

	if x := errorsInsight(&model.ErrorGroupList{}); x.Headline.Code != CodeErrorsNone || len(x.Actions) != 0 {
		t.Errorf("没有错误：%+v", x)
	}
}

func TestErrorInsight(t *testing.T) {
	active := &model.ErrorGroupDetail{
		Group:    model.ErrorGroupItem{Count: 142, State: model.ErrorStateBack, FirstSeen: "2026-11-12T02:40:00Z", IncidentID: "inc-1", Known: true},
		Episodes: []model.ErrorEpisodeView{{StartedAt: "2026-12-01T05:20:00Z"}, {StartedAt: "2026-11-26T10:05:00Z", EndedAt: "2026-11-26T10:22:00Z"}},
		Kills:    []model.ErrorKill{{At: "2026-12-01T05:20:30Z"}},
	}
	x := errorInsight(active)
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

	quiet := errorInsight(&model.ErrorGroupDetail{Group: model.ErrorGroupItem{Count: 0, LastSeen: "2026-11-26T10:22:00Z"}})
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
	if _, err := buildError(ctx, f, Request{ClusterID: "c1", From: now.Add(-time.Hour), To: now}); !errors.Is(err, ErrInvalidParams) {
		t.Errorf("缺指纹：%v", err)
	}
	f.err = model.ErrErrorGroupNotFound
	if _, err := buildError(ctx, f, Request{ClusterID: "c1", Key: "0123456789abcdef", From: now.Add(-time.Hour), To: now}); !errors.Is(err, ErrNotFound) {
		t.Errorf("没有这一种：%v", err)
	}
}

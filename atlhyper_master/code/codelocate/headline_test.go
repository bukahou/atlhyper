package codelocate

import (
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/code/codelocate/origin"
	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
)

func kindsOf(ms []model.ErrorCodeMoment) string {
	var out []string
	for _, m := range ms {
		out = append(out, m.Kind)
	}
	return strings.Join(out, " ")
}

const itemsGo = "internal/items/items.go"

// 出错在处理函数里、外面隔着路由与中间件：栈上中间件也是自己的代码
func itemsStack(first time.Time) errorgroups.CodeEvidence {
	return stackEvidence(first,
		model.ErrorStackFrame{Function: "example.com/shop/internal/items.at", File: "/app/internal/items/items.go", Line: 43},
		model.ErrorStackFrame{Function: "example.com/shop/internal/items.serve", File: "/app/internal/items/items.go", Line: 38},
		model.ErrorStackFrame{Function: "net/http.HandlerFunc.ServeHTTP", File: "/usr/local/go/src/net/http/server.go", Line: 2294},
		model.ErrorStackFrame{Function: "example.com/shop/pkg/server.route", File: "/app/pkg/server/route.go", Line: 54},
		model.ErrorStackFrame{Function: "net/http.HandlerFunc.ServeHTTP", File: "/usr/local/go/src/net/http/server.go", Line: 2294},
		model.ErrorStackFrame{Function: "example.com/shop/pkg/server.limit", File: "/app/pkg/server/limit.go", Line: 27})
}

// 上线很久之后才第一次出错：判断仍是新引入，结论另给一种，页面不当成刚发布的问题写
func TestHeadlineOf_IntroducedLate(t *testing.T) {
	secs := func(d time.Duration) *int64 { s := int64(d / time.Second); return &s }
	for _, c := range []struct {
		gap  *int64
		want string
	}{
		{nil, model.CodeHeadIntroduced},
		{secs(2 * time.Minute), model.CodeHeadIntroduced},
		{secs(lateIntroducedAfter), model.CodeHeadIntroduced},
		{secs(lateIntroducedAfter + time.Second), model.CodeHeadIntroducedLate},
		{secs(46 * 24 * time.Hour), model.CodeHeadIntroducedLate},
	} {
		v := &model.ErrorCodeView{Primary: &model.ErrorCodePrimary{}, Origin: model.CodeOrigin{Verdict: origin.VerdictIntroduced, GapSeconds: c.gap}}
		if got := headlineOf(v, time.Now()).Kind; got != c.want {
			t.Errorf("隔 %v：%s（要 %s）", c.gap, got, c.want)
		}
	}
}

// 新引入：结论、三个时刻、上线到第一次出错隔了多久；第一回不另列「这一回开始」；先列出错的那条线
func TestLocateError_HeadlineIntroduced(t *testing.T) {
	host := &fakeHost{order: []string{shaOld, shaChange, shaLive}, tree: []string{itemsGo, "pkg/server/route.go", "pkg/server/limit.go"},
		blame: map[string][]codehost.BlameRange{
			itemsGo:               {{StartLine: 1, EndLine: 90, Commit: codehost.Commit{SHA: shaChange, Message: "加条目接口", Date: tHist.Add(47 * time.Hour)}}},
			"pkg/server/route.go": {{StartLine: 1, EndLine: 90, Commit: codehost.Commit{SHA: shaOld, Date: tHist.Add(-time.Hour)}}},
		}}
	first := tHist.Add(48*time.Hour + 2*time.Minute)
	ev := itemsStack(first)
	ev.EpisodeStart = first
	v := locate(t, locateFixture(host, ev, twoReleases()), true)
	if v.Headline.Kind != model.CodeHeadIntroduced || v.Headline.Fix != "" || v.Headline.UnchangedSeconds != nil {
		t.Errorf("结论：%+v", v.Headline)
	}
	if got := kindsOf(v.Timeline); got != "changed live first_seen" || v.Timeline[1].GapSeconds == nil || *v.Timeline[1].GapSeconds != 120 || v.Timeline[0].GapSeconds != nil {
		t.Errorf("时刻：%s %+v", got, v.Timeline)
	}
	if p := v.CallPath; len(p.Listed) != 3 || p.Listed[2].Frame != 3 || p.Listed[2].LibBefore != 1 || p.RestOwn != 1 || p.RestLib != 1 {
		t.Errorf("调用经过：%+v", p)
	}
	// 过了一阵又出现：多一个「这一回开始」
	ev.EpisodeStart = first.Add(40 * time.Hour)
	if v = locate(t, locateFixture(host, ev, twoReleases()), true); kindsOf(v.Timeline) != "changed live first_seen episode" {
		t.Errorf("又出现的时刻：%+v", v.Timeline)
	}
}

// 旧问题两种：有发布记录以来没改过；改动上线之前就有。时刻按先后排
func TestLocateError_HeadlinePreexisting(t *testing.T) {
	host := &fakeHost{order: []string{shaChange, shaOld, shaLive}, tree: []string{itemsGo},
		blame: map[string][]codehost.BlameRange{itemsGo: {{StartLine: 1, EndLine: 90, Commit: codehost.Commit{SHA: shaChange, Date: tHist.Add(-30 * 24 * time.Hour)}}}}}
	l := locateFixture(host, itemsStack(tHist.Add(72*time.Hour)), twoReleases())
	l.now = func() time.Time { return tHist.Add(30 * 24 * time.Hour) }
	v := locate(t, l, true)
	if v.Headline.Kind != model.CodeHeadCodeUnchanged || v.Headline.UnchangedSeconds == nil || *v.Headline.UnchangedSeconds != 60*24*3600 {
		t.Errorf("有发布记录以来没改过：%+v", v.Headline)
	}
	if got := kindsOf(v.Timeline); got != "changed live first_seen" || !v.Timeline[1].Before {
		t.Errorf("早于发布记录就在运行：%s %+v", got, v.Timeline)
	}
	host = &fakeHost{order: []string{shaOld, shaChange, shaLive}, tree: []string{itemsGo},
		blame: map[string][]codehost.BlameRange{itemsGo: {{StartLine: 1, EndLine: 90, Commit: codehost.Commit{SHA: shaChange, Date: tHist.Add(24 * time.Hour)}}}}}
	v = locate(t, locateFixture(host, itemsStack(tHist.Add(time.Hour)), twoReleases()), true)
	if v.Headline.Kind != model.CodeHeadErrorBeforeChange || kindsOf(v.Timeline) != "first_seen changed live" {
		t.Errorf("改动上线之前就有：%+v %+v", v.Headline, v.Timeline)
	}
}

// 没定位到：说清是哪一种、怎么才能有；没有 traces.read 时也照样是合格的形状
func TestLocateError_HeadlineNotLocated(t *testing.T) {
	host := &fakeHost{order: []string{shaOld, shaLive}, tree: []string{"internal/checkout/routes.go"}, search: []codehost.CodeSearchResult{{Path: "internal/checkout/routes.go"}}}
	ev := errorgroups.CodeEvidence{Namespace: "shop", Service: "checkout", Environment: "dev", FirstSeen: tHist, StackSample: -1, Samples: []apm.ErrorSample{{Pod: pod(), Route: "/cart"}}}
	v := locate(t, locateFixture(host, ev, twoReleases()), true)
	if v.Headline.Kind != model.CodeHeadNotLocated || v.Headline.Fix != model.CodeFixRecordException || len(v.Candidates) != 1 || len(v.CallPath.Listed) != 0 {
		t.Errorf("按路由搜到候选：%+v %+v", v.Headline, v.CallPath)
	}
	v = locate(t, locateFixture(host, ev, nil), false)
	if v.Headline.Kind != model.CodeHeadNotLocated || v.Headline.Fix != "" || v.Timeline == nil || v.CallPath.Listed == nil || v.ReleasesBeforeEpisode == nil {
		t.Errorf("没有权限：%+v", v)
	}
}

func TestFixOf(t *testing.T) {
	for want, reasons := range map[string][]string{
		model.CodeFixPickRange:       {model.CodeLocNoSamples},
		model.CodeFixRegisterSource:  {model.CodeLocNoCodeSource, model.CodeLocNoStack}, // 先有仓库，栈才有用
		model.CodeFixAllowRepo:       {model.CodeLocRepoNotReadable},
		model.CodeFixLabelImage:      {model.CodeLocRevisionUnknown, model.CodeLocNoStack},
		model.CodeFixRetryLater:      {model.CodeLocNoStack, model.CodeLocSearchRateLimited},
		model.CodeFixRecordException: {model.CodeLocNoStack, model.CodeLocNoRoute},
		model.CodeFixStackFormat:     {model.CodeLocStackUnrecognized, model.CodeLocNoRoute},
		model.CodeFixNone:            {model.CodeLocNoOwnFrame, model.CodeLocOnlyGenerated},
	} {
		if got := fixOf(reasons); got != want {
			t.Errorf("%v：得到 %q，期望 %q", reasons, got, want)
		}
	}
}

// 说不清先后、比保留期还老：时刻标「更早」，不在线上的不列
func TestTimelineOf_Edges(t *testing.T) {
	got := timelineOf(model.CodeOrigin{LastChange: &model.CodeCommitRef{At: "2026-12-10T00:00:00Z"}, LiveSince: &model.CodeLiveSince{Basis: origin.LiveNotInHistory},
		FirstSeen: &model.CodeFirstSeen{At: "2026-09-10T00:00:00Z", Basis: firstSeenRetentionFloor}}, tHist.Add(30*time.Second))
	if kindsOf(got) != "first_seen changed episode" || !got[0].Before {
		t.Errorf("时刻：%+v", got)
	}
	if got := timelineOf(model.CodeOrigin{}, time.Time{}); got == nil || len(got) != 0 {
		t.Errorf("都不知道时是空数组：%+v", got)
	}
}

// 老错误又出现：另给这一回之前的发布（第一次出现之前已经列过的不重复）；调查不要时不多调 GitHub
func TestLocateError_EpisodeReleases(t *testing.T) {
	host := &fakeHost{order: []string{shaOld, shaChange, shaLive}, tree: []string{itemsGo},
		blame: map[string][]codehost.BlameRange{itemsGo: {{StartLine: 1, EndLine: 90, Commit: codehost.Commit{SHA: shaOld, Date: tHist.Add(-time.Hour)}}}}}
	ev := itemsStack(tHist.Add(time.Hour)) // 第一次出现在第二次发布之前
	ev.EpisodeStart = tHist.Add(50 * time.Hour)
	l := locateFixture(host, ev, twoReleases())
	ask := func(want bool) *model.ErrorCodeView {
		v, err := l.LocateError(t.Context(), ErrorQuery{ClusterID: "cluster-a", Fingerprint: "fp", From: tHist, To: tHist.Add(time.Hour), CanReadContent: true, EpisodeReleases: want})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	v := ask(true)
	if len(v.Origin.ReleasesBefore) != 0 || len(v.ReleasesBeforeEpisode) != 1 || v.ReleasesBeforeEpisode[0].ToRevision != "3333333" || v.ReleasesBeforeEpisode[0].Commits != 2 {
		t.Errorf("这一回之前的发布：%+v %+v", v.Origin.ReleasesBefore, v.ReleasesBeforeEpisode)
	}
	if v := ask(false); len(v.ReleasesBeforeEpisode) != 0 {
		t.Errorf("没要时不给：%+v", v.ReleasesBeforeEpisode)
	}
	l.d.Errors.(*fakeErrors).ev.FirstSeen = tHist.Add(49 * time.Hour)
	if v := ask(true); len(v.Origin.ReleasesBefore) != 1 || len(v.ReleasesBeforeEpisode) != 0 {
		t.Errorf("已经列过的不重复：%+v %+v", v.Origin.ReleasesBefore, v.ReleasesBeforeEpisode)
	}
	if !slices.Contains(v.Origin.Reasons, origin.ReasonCodeUnchangedSinceBeforeHistory) {
		t.Errorf("判断不受影响：%+v", v.Origin.Reasons)
	}
}

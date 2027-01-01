package casefile

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/investigate/ai/prompts"
	"AtlHyper/atlhyper_master/investigate/investigation/casefile/casefiletest"
	"AtlHyper/atlhyper_master/investigate/investigation/report"
	"AtlHyper/atlhyper_master/investigate/investigation/report/reporttest"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// codeLocatorFake 按指纹给定位结果，记下调了几次
type codeLocatorFake struct {
	views map[string]*model.ErrorCodeView
	calls int
}

func (f *codeLocatorFake) LocateError(_ context.Context, q codelocate.ErrorQuery) (*model.ErrorCodeView, error) {
	f.calls++
	return f.views[q.Fingerprint], nil
}

// errorListFake 挂在这起事件上的错误，按 errorgroups.ErrorsOfIncident 给的先后；条件盯的那一种在前
type errorListFake []model.ErrorGroupItem

func (f errorListFake) ErrorsOfIncident(_ context.Context, q errorgroups.IncidentErrorsQuery) (*errorgroups.IncidentErrors, error) {
	out := &errorgroups.IncidentErrors{Items: slices.Clone(f), From: q.From, To: q.To}
	slices.SortStableFunc(out.Items, func(a, b model.ErrorGroupItem) int {
		if watched := q.Watched; (a.Fingerprint == watched) != (b.Fingerprint == watched) {
			if a.Fingerprint == watched {
				return -1
			}
			return 1
		}
		return 0
	})
	return out, nil
}

var codeT0 = time.Date(2026, 12, 18, 2, 0, 0, 0, time.UTC)

func locatedView() *model.ErrorCodeView {
	return &model.ErrorCodeView{Source: model.CodeSourceRef{Repo: "example-org/example-repo", Revision: reporttest.CodeSHA, Short: "3333333", RepoBasis: "image", RevisionBasis: "image", SampleRevision: model.CodeSampleRevPod},
		Method: model.CodeMethodStack, Precision: model.CodePrecisionLine, Reasons: []string{},
		Primary: &model.ErrorCodePrimary{RepoPath: "internal/checkout/api.go", Line: 188, Function: "checkout.Pay"},
		Origin:  model.CodeOrigin{Verdict: "preexisting", Reasons: []string{"error_before_change"}}}
}

func codeSources(loc *codeLocatorFake, items errorListFake, allow func(string) bool) *Sources {
	e := &Sources{}
	e.AnalysisAllow = allow
	e.Code = NewCodeContext(loc, items, nil)
	return e
}

func codeIncident() *database.AIOpsIncident {
	return &database.AIOpsIncident{ID: "inc-1", ClusterID: "cluster-a", StartedAt: codeT0}
}

// codeQuery 问 inc-1 挂着哪几种错误；watched 是告警条件盯的那一种
func codeQuery(watched string) errorgroups.IncidentErrorsQuery {
	return errorgroups.IncidentErrorsQuery{ClusterID: "cluster-a", IncidentID: "inc-1", Watched: watched, From: codeT0, To: codeT0.Add(time.Hour)}
}

// 「代码位置」一节：有定位、只有候选、定位不到、没有挂在事件上的错误四种文字；⛔ 不含代码；同一事件再组装用同一份（不再调定位）
func TestCodeContext_Render(t *testing.T) {
	items := errorListFake{
		{Fingerprint: "bbbbbbbbbbbbbbbb", Namespace: "shop", Service: "gateway", Count: 9},
		{Fingerprint: "aaaaaaaaaaaaaaaa", Namespace: "shop", Service: "checkout", Count: 5},
		{Fingerprint: "cccccccccccccccc", Namespace: "shop", Service: "cart", Count: 1}, // 第三种：不对
	}
	cand := &model.ErrorCodeView{Source: model.CodeSourceRef{Repo: "example-org/example-repo", Revision: reporttest.CodeSHA, Short: "3333333"}, Method: model.CodeMethodSearch,
		Precision: model.CodePrecisionCandidates, Reasons: []string{"no_stack"}, Candidates: []model.CodeCandidate{{RepoPath: "internal/gateway/routes.go"}},
		Origin: model.CodeOrigin{Verdict: "unknown", Reasons: []string{"location_not_precise"}}}
	loc := &codeLocatorFake{views: map[string]*model.ErrorCodeView{"aaaaaaaaaaaaaaaa": locatedView(), "bbbbbbbbbbbbbbbb": cand}}
	e := codeSources(loc, items, casefiletest.AllowAll)
	ev := e.collectCode(context.Background(), codeQuery(""))
	got := ev.render(time.UTC)
	for _, want := range []string{"服务 shop/gateway 的一种错误（指纹 bbbbbbbbbbbbbbbb）", "只有候选：internal/gateway/routes.go",
		"服务 shop/checkout", "主位置 internal/checkout/api.go:188（checkout.Pay）", "旧问题", "example-org/example-repo @ 3333333"} {
		if !strings.Contains(got, want) {
			t.Errorf("缺「%s」：\n%s", want, got)
		}
	}
	if strings.Contains(got, "cccccccccccccccc") || strings.Index(got, "gateway") > strings.Index(got, "checkout") {
		t.Errorf("照给的先后取前两种：\n%s", got)
	}
	if strings.Contains(got, "func ") || strings.Contains(got, "return") {
		t.Errorf("不含代码：\n%s", got)
	}
	again := e.collectCode(context.Background(), codeQuery("")).render(time.UTC)
	if again != got || loc.calls != 2 {
		t.Errorf("再组装一次：调了 %d 次定位，文字一样 %v", loc.calls, again == got)
	}

	// 定位不到（没有代码来源）
	failed := &model.ErrorCodeView{Source: model.CodeSourceRef{}, Method: model.CodeMethodNone, Reasons: []string{model.CodeLocNoCodeSource},
		Origin: model.CodeOrigin{Verdict: "unknown", Reasons: []string{model.CodeLocNoCodeSource}}}
	e = codeSources(&codeLocatorFake{views: map[string]*model.ErrorCodeView{"aaaaaaaaaaaaaaaa": failed}}, items[1:2], casefiletest.AllowAll)
	if got := e.collectCode(context.Background(), codeQuery("")).render(time.UTC); !strings.Contains(got, "定位不到出错的代码：不知道这个服务的仓库") {
		t.Errorf("定位不到：\n%s", got)
	}
	// 没有挂在事件上的错误
	e = codeSources(&codeLocatorFake{}, nil, casefiletest.AllowAll)
	if got := e.collectCode(context.Background(), codeQuery("")).render(time.UTC); !strings.Contains(got, "没有挂在它上面的错误") {
		t.Errorf("没有错误：\n%s", got)
	}
	// 读这一节的权限不够：不调定位
	none := &codeLocatorFake{}
	e = codeSources(none, items, func(p string) bool { return p != "code.read" })
	if got := e.collectCode(context.Background(), codeQuery("")).render(time.UTC); !strings.Contains(got, "这一节不给") || none.calls != 0 {
		t.Errorf("没有权限：%s（调了 %d 次）", got, none.calls)
	}
	// 条件盯的那一种排在最前
	e = codeSources(&codeLocatorFake{views: map[string]*model.ErrorCodeView{}}, items, casefiletest.AllowAll)
	if got := e.collectCode(context.Background(), codeQuery("cccccccccccccccc")).render(time.UTC); !strings.HasPrefix(got, "- 服务 shop/cart") {
		t.Errorf("条件盯的那一种：\n%s", got)
	}
}

// 这一节写在用户消息里（后台摘要与深度分析同一段正文），系统提示词逐字不变
func TestCodeContext_InUserMessageNotSystem(t *testing.T) {
	pc := &prompts.IncidentPromptContext{IncidentSummary: "事件概要", CodeLocations: "- 服务 shop/checkout 的一种错误"}
	bg := prompts.BuildBackgroundPrompt(pc)
	if !strings.Contains(bg.User, "## "+prompts.CodeSection+"\n<") || !strings.Contains(bg.User, "\n- 服务 shop/checkout") || strings.Contains(bg.System, "- 服务 shop/checkout 的一种错误") {
		t.Errorf("后台摘要：%s", bg.User)
	}
	if !strings.Contains(prompts.BuildAnalysisUserPrompt(pc), prompts.CodeSection) {
		t.Error("深度分析的用户消息里没有这一节")
	}
	a := prompts.BuildAnalysisPrompt(5, report.ReportName, CodeReading(true), nil)
	if a != prompts.BuildAnalysisPrompt(5, report.ReportName, CodeReading(true), nil) {
		t.Error("同一份清单两次渲染不同")
	}
}

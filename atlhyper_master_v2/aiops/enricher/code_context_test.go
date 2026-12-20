package enricher

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/ai/prompts"
	"AtlHyper/atlhyper_master_v2/codelocate"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/errorgroups"
	"AtlHyper/atlhyper_master_v2/model"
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

type errorListFake []model.ErrorGroupItem

func (f errorListFake) List(context.Context, errorgroups.ListQuery) (*model.ErrorGroupList, error) {
	return &model.ErrorGroupList{Items: f}, nil
}

var codeT0 = time.Date(2026, 12, 18, 2, 0, 0, 0, time.UTC)

func locatedView() *model.ErrorCodeView {
	return &model.ErrorCodeView{Source: model.CodeSourceRef{Repo: "example-org/example-repo", Revision: codeSHA, Short: "3333333", RepoBasis: "image", RevisionBasis: "image", SampleRevision: model.CodeSampleRevPod},
		Method: model.CodeMethodStack, Precision: model.CodePrecisionLine, Reasons: []string{},
		Primary: &model.ErrorCodePrimary{RepoPath: "internal/checkout/api.go", Line: 188, Function: "checkout.Pay"},
		Origin:  model.CodeOrigin{Verdict: "preexisting", Reasons: []string{"error_before_change"}}}
}

func codeEnricher(loc *codeLocatorFake, items errorListFake, allow func(string) bool) *Enricher {
	e := NewEnricher(nil, nil, nil)
	e.analysisAllow = allow
	e.SetCodeLocations(loc, items, nil)
	return e
}

func codeIncident() *database.AIOpsIncident {
	return &database.AIOpsIncident{ID: "inc-1", ClusterID: "cluster-a", StartedAt: codeT0}
}

// 「代码位置」一节：有定位、只有候选、定位不到、没有挂在事件上的错误四种文字；⛔ 不含代码；同一事件再组装用同一份（不再调定位）
func TestCodeContext_Render(t *testing.T) {
	items := errorListFake{
		{Fingerprint: "aaaaaaaaaaaaaaaa", Namespace: "shop", Service: "checkout", IncidentID: "inc-1", Count: 5},
		{Fingerprint: "bbbbbbbbbbbbbbbb", Namespace: "shop", Service: "gateway", IncidentID: "inc-1", Count: 9},
		{Fingerprint: "cccccccccccccccc", Namespace: "shop", Service: "cart", IncidentID: "inc-1", Count: 1},   // 第三种：不对
		{Fingerprint: "dddddddddddddddd", Namespace: "shop", Service: "other", IncidentID: "inc-9", Count: 99}, // 别的事件的
	}
	cand := &model.ErrorCodeView{Source: model.CodeSourceRef{Repo: "example-org/example-repo", Revision: codeSHA, Short: "3333333"}, Method: model.CodeMethodSearch,
		Precision: model.CodePrecisionCandidates, Reasons: []string{"no_stack"}, Candidates: []model.CodeCandidate{{RepoPath: "internal/gateway/routes.go"}},
		Origin: model.CodeOrigin{Verdict: "unknown", Reasons: []string{"location_not_precise"}}}
	loc := &codeLocatorFake{views: map[string]*model.ErrorCodeView{"aaaaaaaaaaaaaaaa": locatedView(), "bbbbbbbbbbbbbbbb": cand}}
	e := codeEnricher(loc, items, allowAll)
	ev := e.collectCode(context.Background(), codeIncident(), codeT0, codeT0.Add(time.Hour), nil)
	got := ev.render(time.UTC)
	for _, want := range []string{"服务 shop/gateway 的一种错误（指纹 bbbbbbbbbbbbbbbb）", "只有候选：internal/gateway/routes.go",
		"服务 shop/checkout", "主位置 internal/checkout/api.go:188（checkout.Pay）", "旧问题", "example-org/example-repo @ 3333333"} {
		if !strings.Contains(got, want) {
			t.Errorf("缺「%s」：\n%s", want, got)
		}
	}
	if strings.Contains(got, "cccccccccccccccc") || strings.Contains(got, "dddddddddddddddd") || strings.Index(got, "gateway") > strings.Index(got, "checkout") {
		t.Errorf("按次数取前两种、只取这起事件的：\n%s", got)
	}
	if strings.Contains(got, "func ") || strings.Contains(got, "return") {
		t.Errorf("不含代码：\n%s", got)
	}
	again := e.collectCode(context.Background(), codeIncident(), codeT0, codeT0.Add(2*time.Hour), nil).render(time.UTC)
	if again != got || loc.calls != 2 {
		t.Errorf("再组装一次：调了 %d 次定位，文字一样 %v", loc.calls, again == got)
	}

	// 定位不到（没有代码来源）
	failed := &model.ErrorCodeView{Source: model.CodeSourceRef{}, Method: model.CodeMethodNone, Reasons: []string{model.CodeLocNoCodeSource},
		Origin: model.CodeOrigin{Verdict: "unknown", Reasons: []string{model.CodeLocNoCodeSource}}}
	e = codeEnricher(&codeLocatorFake{views: map[string]*model.ErrorCodeView{"aaaaaaaaaaaaaaaa": failed}}, items[:1], allowAll)
	if got := e.collectCode(context.Background(), codeIncident(), codeT0, codeT0, nil).render(time.UTC); !strings.Contains(got, "定位不到出错的代码：不知道这个服务的仓库") {
		t.Errorf("定位不到：\n%s", got)
	}
	// 没有挂在事件上的错误
	e = codeEnricher(&codeLocatorFake{}, items[3:], allowAll)
	if got := e.collectCode(context.Background(), codeIncident(), codeT0, codeT0, nil).render(time.UTC); !strings.Contains(got, "没有挂在它上面的错误") {
		t.Errorf("没有错误：\n%s", got)
	}
	// 读这一节的权限不够：不调定位
	none := &codeLocatorFake{}
	e = codeEnricher(none, items, func(p string) bool { return p != "code.read" })
	if got := e.collectCode(context.Background(), codeIncident(), codeT0, codeT0, nil).render(time.UTC); !strings.Contains(got, "这一节不给") || none.calls != 0 {
		t.Errorf("没有权限：%s（调了 %d 次）", got, none.calls)
	}
	// 条件盯的那一种排在最前
	e = codeEnricher(&codeLocatorFake{views: map[string]*model.ErrorCodeView{}}, items, allowAll)
	target := &model.ConditionTargetView{Kind: model.ConditionTargetErrorGroup, Name: "cccccccccccccccc"}
	if got := e.collectCode(context.Background(), codeIncident(), codeT0, codeT0, target).render(time.UTC); !strings.HasPrefix(got, "- 服务 shop/cart") {
		t.Errorf("条件盯的那一种：\n%s", got)
	}
}

// 这一节写在用户消息里（后台摘要与深度分析同一段正文），系统提示词逐字不变
func TestCodeContext_InUserMessageNotSystem(t *testing.T) {
	pc := &prompts.IncidentPromptContext{IncidentSummary: "事件概要", CodeLocations: "- 服务 shop/checkout 的一种错误"}
	bg := prompts.BuildBackgroundPrompt(pc)
	if !strings.Contains(bg.User, "## "+prompts.CodeSection+"\n- 服务 shop/checkout") || strings.Contains(bg.System, "shop/checkout") {
		t.Errorf("后台摘要：%s", bg.User)
	}
	if !strings.Contains(prompts.BuildAnalysisUserPrompt(pc), prompts.CodeSection) {
		t.Error("深度分析的用户消息里没有这一节")
	}
	a := prompts.BuildAnalysisPrompt(5, ReportName, codeReading(true), nil)
	if a != prompts.BuildAnalysisPrompt(5, ReportName, codeReading(true), nil) {
		t.Error("同一份清单两次渲染不同")
	}
}

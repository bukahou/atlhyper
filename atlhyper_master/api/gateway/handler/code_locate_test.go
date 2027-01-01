package handler

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"AtlHyper/api/contract"
	"AtlHyper/atlhyper_master/api/gateway/handler/handlertest"
	"AtlHyper/atlhyper_master/api/gateway/middleware"
	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/shared/codeframe"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// fakeLocate 记下收到的条件；private 决定读到的是不是私有仓库
type fakeLocate struct {
	private bool
	errQ    codelocate.ErrorQuery
	err     error
	edit    func(*model.ErrorCodeView)
}

func (f *fakeLocate) LocateError(_ context.Context, q codelocate.ErrorQuery) (*model.ErrorCodeView, error) {
	f.errQ = q
	gap := int64(180)
	out := &model.ErrorCodeView{Source: model.CodeSourceRef{Repo: "example-org/example-repo", Revision: strings.Repeat("3", 40), Short: "3333333", RepoBasis: "image", RevisionBasis: "image"},
		Method: "stack", Precision: "line", Reasons: []string{},
		Frames:  []model.ErrorCodeFrame{{Index: 0, Function: "shop.Pay", File: "/app/shop/pay.go", Line: 9, Class: "own", RepoPath: "shop/pay.go", Match: "exact", Candidates: []string{}, URL: "https://github.com/example-org/example-repo/blob/3/shop/pay.go#L9"}},
		Primary: &model.ErrorCodePrimary{FrameIndex: 0, RepoPath: "shop/pay.go", Line: 9, Function: "shop.Pay"}, Candidates: []model.CodeCandidate{},
		Origin: model.CodeOrigin{Verdict: "introduced", Reasons: []string{}, Lines: []model.CodeLineRange{{FrameIndex: 0, Path: "shop/pay.go", From: 6, To: 12}},
			LastChange: &model.CodeCommitRef{SHA: strings.Repeat("2", 40), Short: "2222222", FrameIndex: 0}, LiveSince: &model.CodeLiveSince{Basis: "history", At: "2026-12-12T00:00:00Z"},
			FirstSeen: &model.CodeFirstSeen{At: "2026-12-12T00:03:00Z", Basis: "error_group"}, ReleasesBefore: []model.CodeReleaseNear{}, GapSeconds: &gap},
		CallPath: codeframe.CallPath{Listed: []codeframe.CallPathStep{{Frame: 0}}}, Headline: model.ErrorCodeHeadline{Kind: model.CodeHeadIntroduced},
		Timeline: []model.ErrorCodeMoment{{Kind: model.CodeMomentChanged, At: "2026-12-11T23:00:00Z"}, {Kind: model.CodeMomentLive, At: "2026-12-12T00:00:00Z", GapSeconds: &gap},
			{Kind: model.CodeMomentFirstSeen, At: "2026-12-12T00:03:00Z"}, {Kind: model.CodeMomentEpisode, At: "2026-12-19T00:00:00Z"}},
		ReleasesBeforeEpisode: []model.CodeReleaseNear{{At: "2026-12-18T00:00:00Z", Workload: "shop/deployment/checkout", FromRevision: "3333333", ToRevision: "4444444", Compared: true, Commits: 1, TouchedStackFiles: []string{}}}}
	if f.edit != nil {
		f.edit(out)
	}
	return out, f.err
}

func (f *fakeLocate) Snippet(_ context.Context, t codelocate.CodeTarget, path string, line, _, _ int) (*codelocate.CodeRead[model.CodeSnippet], error) {
	if t.Service == "nope" {
		return nil, codelocate.ErrServiceNotFound
	}
	if t.Service == "unreadable" {
		return nil, codelocate.ErrCodeNotReadable
	}
	v := model.CodeSnippet{Repo: "example-org/example-repo", Revision: strings.Repeat("3", 40), Path: path, StartLine: line - 1, Highlight: line, Lines: []string{"a", "b", "c"}, TotalLines: 10}
	return &codelocate.CodeRead[model.CodeSnippet]{Value: v, Repo: v.Repo, SHA: v.Revision, Private: f.private}, nil
}

func (f *fakeLocate) CommitDetail(_ context.Context, _ codelocate.CodeTarget, sha string) (*codelocate.CodeRead[model.CodeCommitDetail], error) {
	v := model.CodeCommitDetail{Repo: "example-org/example-repo", SHA: sha, Short: sha[:7], Files: []model.CodeCommitFile{{Path: "a.go", Status: "modified"}}, FilesShown: 1}
	return &codelocate.CodeRead[model.CodeCommitDetail]{Value: v, Repo: v.Repo, SHA: sha, Private: f.private}, nil
}

func (f *fakeLocate) PathHistory(context.Context, codelocate.CodeTarget, string, int) (*codelocate.CodeRead[model.CodePathHistory], error) {
	v := model.CodePathHistory{Repo: "example-org/example-repo", Items: []model.CodePathCommit{{SHA: strings.Repeat("2", 40), Short: "2222222", LiveBasis: "history"}}}
	return &codelocate.CodeRead[model.CodePathHistory]{Value: v}, nil
}

func (f *fakeLocate) FixLines(_ context.Context, fixes []model.InvestigationCodeFix) codelocate.FixRead {
	out := codelocate.FixRead{Items: []model.CodeFixView{}, PrivateReads: map[string][]string{}}
	for _, x := range fixes {
		out.Items = append(out.Items, model.CodeFixView{InvestigationCodeFix: x, Lines: []model.CodeFixLine{{Op: model.CodeFixDel, Line: 4, Text: "return items[n]"}, {Op: model.CodeFixAdd, Line: 4, Text: "return items[n-1]"}}})
		if f.private {
			out.PrivateReads[x.Repo] = append(out.PrivateReads[x.Repo], "abc:shop/items.go#L4-L4")
		}
	}
	return out
}

func newLocateHandler(f *fakeLocate) *CodeLocateHandler {
	h := NewCodeLocateHandler(f)
	h.now = func() time.Time { return time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC) }
	return h
}

// 四个接口的响应与规格一致；错误的代码位置按调用者有没有 traces.read 交给定位（内容级另判）
func TestCodeLocate_MatchSpec(t *testing.T) {
	f := &fakeLocate{}
	h := newLocateHandler(f)
	rec := serveCode(h.ErrorCode, "/api/v2/errors/{fingerprint}/code", http.MethodGet, "/api/v2/errors/0123456789abcdef/code?cluster_id=cluster-a&since=1h", "")
	if rec.Code != http.StatusOK || f.errQ.Fingerprint != "0123456789abcdef" || f.errQ.CanReadContent || !f.errQ.To.Equal(h.now()) {
		t.Fatalf("代码位置：%d %+v %s", rec.Code, f.errQ, rec.Body)
	}
	contract.AssertValid(t, http.MethodGet, "/api/v2/errors/{fingerprint}/code", rec.Code, rec.Body.Bytes())

	for _, c := range []struct{ pattern, target string }{
		{"/api/v2/code/snippet", "/api/v2/code/snippet?cluster_id=cluster-a&namespace=shop&service=checkout&env=dev&path=shop/pay.go&line=9"},
		{"/api/v2/code/commits/{sha}", "/api/v2/code/commits/" + strings.Repeat("2", 40) + "?cluster_id=cluster-a&namespace=shop&service=checkout"},
		{"/api/v2/code/history", "/api/v2/code/history?cluster_id=cluster-a&namespace=shop&service=checkout&path=shop&limit=5"},
	} {
		handler := map[string]http.HandlerFunc{"/api/v2/code/snippet": h.Snippet, "/api/v2/code/commits/{sha}": h.Commit, "/api/v2/code/history": h.History}[c.pattern]
		rec := serveCode(handler, c.pattern, http.MethodGet, c.target, "")
		if rec.Code != http.StatusOK {
			t.Fatalf("%s：%d %s", c.pattern, rec.Code, rec.Body)
		}
		contract.AssertValid(t, http.MethodGet, c.pattern, rec.Code, rec.Body.Bytes())
	}
	for target, want := range map[string]int{
		"/api/v2/code/snippet?cluster_id=cluster-a&service=checkout&path=a.go":                  http.StatusBadRequest, // 缺 line
		"/api/v2/code/snippet?cluster_id=cluster-a&service=checkout&path=a.go&line=1&before=31": http.StatusBadRequest,
		"/api/v2/code/snippet?cluster_id=cluster-a&service=nope&path=a.go&line=1":               http.StatusNotFound,
		"/api/v2/code/snippet?cluster_id=cluster-a&service=unreadable&path=a.go&line=1":         http.StatusConflict,
	} {
		rec := serveCode(h.Snippet, "/api/v2/code/snippet", http.MethodGet, target, "")
		if rec.Code != want {
			t.Errorf("%s：%d，应为 %d", target, rec.Code, want)
		}
		contract.AssertValid(t, http.MethodGet, "/api/v2/code/snippet", rec.Code, rec.Body.Bytes())
	}
}

// 结论的四种情况（新引入 / 旧问题两种 / 说不清）与没定位到时怎么才能有，各种取值都合规格
func TestErrorCode_HeadlineKindsMatchSpec(t *testing.T) {
	serve := func(edit func(*model.ErrorCodeView)) {
		t.Helper()
		f := &fakeLocate{edit: edit}
		rec := serveCode(newLocateHandler(f).ErrorCode, "/api/v2/errors/{fingerprint}/code", http.MethodGet, "/api/v2/errors/0123456789abcdef/code?cluster_id=cluster-a&since=1h", "")
		if rec.Code != http.StatusOK || !f.errQ.EpisodeReleases {
			t.Fatalf("%d %+v %s", rec.Code, f.errQ, rec.Body)
		}
		contract.AssertValid(t, http.MethodGet, "/api/v2/errors/{fingerprint}/code", rec.Code, rec.Body.Bytes())
	}
	days := int64(80 * 24 * 3600)
	for _, kind := range []string{model.CodeHeadIntroduced, model.CodeHeadIntroducedLate, model.CodeHeadErrorBeforeChange, model.CodeHeadCodeUnchanged, model.CodeHeadUndecided} {
		serve(func(v *model.ErrorCodeView) {
			v.Headline = model.ErrorCodeHeadline{Kind: kind, UnchangedSeconds: &days}
		})
	}
	for _, fix := range []string{model.CodeFixNone, model.CodeFixPickRange, model.CodeFixRegisterSource, model.CodeFixAllowRepo, model.CodeFixLabelImage, model.CodeFixRetryLater, model.CodeFixRecordException, model.CodeFixStackFormat} {
		serve(func(v *model.ErrorCodeView) {
			v.Method, v.Precision, v.Primary, v.Frames = model.CodeMethodSearch, model.CodePrecisionCandidates, nil, []model.ErrorCodeFrame{}
			v.Candidates = []model.CodeCandidate{{RepoPath: "src/routes/cart.ts", Via: model.CodeMethodSearch}}
			v.CallPath, v.Timeline = codeframe.CallPath{Listed: []codeframe.CallPathStep{}}, []model.ErrorCodeMoment{}
			v.Headline = model.ErrorCodeHeadline{Kind: model.CodeHeadNotLocated, Fix: fix}
		})
	}
}

// 私有仓库的片段与提交改动：每次读记一条审计（对象是仓库与「提交:路径#行」，⛔ 不记代码）；公开的不记
func TestCodeLocate_PrivateReadsAudited(t *testing.T) {
	for _, private := range []bool{true, false} {
		repo := &handlertest.CapturingAudit{Records: make(chan *database.AuditLog, 2)}
		h := newLocateHandler(&fakeLocate{private: private})
		mux := http.NewServeMux()
		mw := middleware.NewAuditRecorder(repo, "").Record(middleware.AuditConfig{Action: "read", Resource: database.AuditResourceCodeSnippet, OnDemand: true})
		mux.HandleFunc("GET /api/v2/code/snippet", mw(h.Snippet))
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v2/code/snippet?cluster_id=cluster-a&service=checkout&path=shop/pay.go&line=9", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("片段：%d", rec.Code)
		}
		select {
		case log := <-repo.Records:
			if !private {
				t.Errorf("公开仓库不该记：%+v", log)
			} else if log.Target == nil || log.Target.Namespace != "example-org/example-repo" || !strings.HasSuffix(log.Target.Name, ":shop/pay.go#L8-L10") ||
				log.ClusterID != "cluster-a" || strings.Contains(log.RequestBody, "a") && log.RequestBody != "" {
				t.Errorf("审计：%+v %+v", log, log.Target)
			}
		case <-time.After(300 * time.Millisecond):
			if private {
				t.Error("私有仓库的片段没记审计")
			}
		}
	}
}

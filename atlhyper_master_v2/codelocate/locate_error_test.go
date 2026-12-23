package codelocate

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/codehost"
	"AtlHyper/atlhyper_master_v2/codelocate/imagemeta"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/errorgroups"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
)

var (
	shaOld    = strings.Repeat("1", 40) // 有记录的最早一次发布
	shaChange = strings.Repeat("2", 40) // 改出错那几行的提交
	shaLive   = strings.Repeat("3", 40) // 线上
	tHist     = time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC)
)

// fakeHost 假的代码托管：一条直线的历史（order 靠后的包含靠前的），记下每种调用的次数
type fakeHost struct {
	codehost.CodeHost
	cost      time.Duration // 每次调用要多久
	mu        sync.Mutex
	calls     map[string]int
	order     []string
	tree      []string
	truncated bool
	files     map[string]string
	blame     map[string][]codehost.BlameRange
	search    []codehost.CodeSearchResult
	treeErr   error
	searchErr error
}

func (h *fakeHost) hit(op string) {
	h.mu.Lock()
	if h.calls == nil {
		h.calls = map[string]int{}
	}
	h.calls[op]++
	h.mu.Unlock()
	time.Sleep(h.cost)
}

func (h *fakeHost) total() int {
	n := 0
	for _, v := range h.calls {
		n += v
	}
	return n
}

func (h *fakeHost) pos(s string) int {
	for i, x := range h.order {
		if strings.HasPrefix(x, s) {
			return i
		}
	}
	return -1
}

func (h *fakeHost) ResolveCommit(_ context.Context, _, ref string) (string, error) {
	h.hit("resolve")
	if i := h.pos(ref); i >= 0 {
		return h.order[i], nil
	}
	return "", codehost.ErrNotFound
}

func (h *fakeHost) Tree(_ context.Context, _, sha string) (*codehost.Tree, error) {
	h.hit("tree")
	if h.treeErr != nil {
		return nil, h.treeErr
	}
	return &codehost.Tree{SHA: sha, Paths: h.tree, Truncated: h.truncated}, nil
}

func (h *fakeHost) ReadFile(_ context.Context, _, path, _ string) (*codehost.File, error) {
	h.hit("file")
	if c, ok := h.files[path]; ok {
		return &codehost.File{Path: path, Content: c}, nil
	}
	return nil, fmt.Errorf("%w: %s", codehost.ErrNotFound, path)
}

func (h *fakeHost) Blame(_ context.Context, _, _, path string) ([]codehost.BlameRange, error) {
	h.hit("blame")
	if b, ok := h.blame[path]; ok {
		return b, nil
	}
	return nil, codehost.ErrNotFound
}

func (h *fakeHost) CompareCommits(_ context.Context, _, base, head string) (*codehost.Comparison, error) {
	h.hit("compare")
	b, e := h.pos(base), h.pos(head)
	if b < 0 || e < 0 {
		return nil, codehost.ErrNotFound
	}
	out := &codehost.Comparison{Status: codehost.CompareBehind}
	if b == e {
		out.Status = codehost.CompareIdentical
	} else if b < e {
		out.Status = codehost.CompareAhead
		for i := b + 1; i <= e; i++ {
			out.Commits = append(out.Commits, codehost.Commit{SHA: h.order[i]})
		}
	}
	return out, nil
}

func (h *fakeHost) SearchCode(context.Context, string, string) ([]codehost.CodeSearchResult, error) {
	h.hit("search")
	return h.search, h.searchErr
}

func (h *fakeHost) GetCommit(_ context.Context, _, sha string) (*codehost.CommitDetail, error) {
	h.hit("commit")
	return &codehost.CommitDetail{Commit: codehost.Commit{SHA: sha, Message: "修一处\n\n细节", Author: "dev-a", Date: tHist}, Files: []codehost.CommitFile{
		{Path: "internal/checkout/api.go", Status: "modified", Additions: 2, Deletions: 1, Patch: "@@ -1 +1 @@\n-a\n+b"},
		{Path: "deploy/.env", Status: "modified", Patch: "+PASSWORD=x"},
	}}, nil
}

func (h *fakeHost) ListCommits(_ context.Context, _ string, q codehost.CommitQuery) ([]codehost.Commit, error) {
	h.hit("commits")
	i := h.pos(q.Ref)
	var out []codehost.Commit
	for ; i >= 0; i-- {
		out = append(out, codehost.Commit{SHA: h.order[i], Message: "提交 " + h.order[i][:1], Date: tHist})
	}
	return out, nil
}

// fakeErrors 一种错误的证据
type fakeErrors struct{ ev errorgroups.CodeEvidence }

func (f *fakeErrors) CodeEvidence(_ context.Context, q errorgroups.DetailQuery) (*errorgroups.CodeEvidence, error) {
	ev := f.ev
	if !q.CanReadContent {
		ev.Samples, ev.Stack, ev.StackSample = []apm.ErrorSample{}, nil, -1
	}
	return &ev, nil
}

// fakeHistory 版本历史
type fakeHistory []database.WorkloadRevision

func (f fakeHistory) ListWorkloadRevisions(context.Context, string, string, string, string, int) ([]database.WorkloadRevision, error) {
	return f, nil
}

type fakeVisibility bool

func (f fakeVisibility) Private(context.Context, string) (bool, error) { return bool(f), nil }

// locateFixture 服务 shop/checkout@dev 落在 shop/checkout，镜像标注给出仓库与线上提交 shaLive；
// 版本历史：shaOld（tHist 起）→ shaLive（tHist + 2 天起）
func locateFixture(host codehost.CodeHost, ev errorgroups.CodeEvidence, hist fakeHistory) *Locator {
	snap := svcSnap("shop", "checkout", "dev", "shop", nil, "ghcr.io/example-org/checkout:dev-3333333", digA)
	images := mapImages{
		digA: {Status: imagemeta.StatusOK, Source: "https://github.com/example-org/example-repo", Revision: shaLive},
		digB: {Status: imagemeta.StatusOK, Source: "https://github.com/example-org/example-repo", Revision: shaOld},
	}
	l, _ := newTestLocator(snap, images)
	l.d.Code, l.d.Errors, l.d.History, l.d.Visibility = host, &fakeErrors{ev: ev}, hist, fakeVisibility(true)
	return l
}

func twoReleases() fakeHistory {
	return fakeHistory{
		{Container: "app", Digest: digB, ImageRef: "ghcr.io/example-org/checkout:dev-1111111", FirstSeen: tHist},
		{Container: "app", Digest: digA, ImageRef: "ghcr.io/example-org/checkout:dev-3333333", FirstSeen: tHist.Add(48 * time.Hour)},
	}
}

func pod() string { return "checkout-1-a" }

func locate(t *testing.T, l *Locator, canRead bool) *model.ErrorCodeView {
	t.Helper()
	v, err := l.LocateError(context.Background(), ErrorQuery{ClusterID: "cluster-a", Fingerprint: "fp", From: tHist, To: tHist.Add(time.Hour), CanReadContent: canRead})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

func stackEvidence(firstSeen time.Time, frames ...model.ErrorStackFrame) errorgroups.CodeEvidence {
	return errorgroups.CodeEvidence{Namespace: "shop", Service: "checkout", Environment: "dev", FirstSeen: firstSeen,
		Samples: []apm.ErrorSample{{Pod: pod(), Stacktrace: "…", Timestamp: firstSeen}}, Stack: &model.ErrorStack{Frames: frames}, StackSample: 0}
}

// JVM：类名名单里的前缀（org.springframework.）不再把自己的代码判成库；主位置对到仓库文件与行；
// 出错那几行在有记录之前就是这样、错误出现在记录之内 → 旧问题（code_unchanged_since_before_history）
func TestLocateError_JVMPreexisting(t *testing.T) {
	host := &fakeHost{order: []string{shaChange, shaOld, shaLive},
		tree: []string{"src/main/java/org/springframework/example/shop/system/CrashController.java"},
		blame: map[string][]codehost.BlameRange{"src/main/java/org/springframework/example/shop/system/CrashController.java": {
			{StartLine: 1, EndLine: 100, Commit: codehost.Commit{SHA: shaChange, Message: "初版", Date: tHist.Add(-30 * 24 * time.Hour)}}}}}
	ev := stackEvidence(tHist.Add(72*time.Hour),
		model.ErrorStackFrame{Function: "org.springframework.example.shop.system.CrashController.triggerException", File: "CrashController.java", Line: 37, Class: "lib"},
		model.ErrorStackFrame{Function: "java.base/jdk.internal.reflect.DirectMethodHandleAccessor.invoke", File: "DirectMethodHandleAccessor.java", Line: 103, Class: "lib"})
	v := locate(t, locateFixture(host, ev, twoReleases()), true)
	if v.Method != model.CodeMethodStack || v.Precision != model.CodePrecisionLine || v.Primary == nil ||
		v.Primary.RepoPath != "src/main/java/org/springframework/example/shop/system/CrashController.java" || v.Primary.Line != 37 {
		t.Fatalf("主位置：%+v %+v", v, v.Primary)
	}
	if v.Frames[0].Class != "own" || v.Frames[0].Match != "exact" || v.Frames[1].Class != "lib" || v.Frames[1].Match != "not_found" ||
		!strings.Contains(v.Frames[0].URL, "/blob/"+shaLive+"/src/main/java/") || !strings.HasSuffix(v.Frames[0].URL, "#L37") {
		t.Errorf("帧：%+v", v.Frames)
	}
	if v.Source.Repo != "example-org/example-repo" || v.Source.Revision != shaLive || v.Source.RevisionBasis != "image" || !v.Source.Private {
		t.Errorf("来源：%+v", v.Source)
	}
	o := v.Origin
	if o.Verdict != "preexisting" || !slices.Equal(o.Reasons, []string{"code_unchanged_since_before_history"}) || o.LastChange == nil || o.LastChange.SHA != shaChange ||
		o.LiveSince == nil || o.LiveSince.Basis != "before_history" || o.FirstSeen == nil || o.FirstSeen.Basis != "error_group" ||
		len(o.Lines) != 1 || o.Lines[0].From != 34 || o.Lines[0].To != 40 {
		t.Errorf("新旧判断：%+v", o)
	}
}

// Go 不带 -trimpath（/app/…）：对得上；改动随第二次发布上线，之后才第一次出错 → 新引入，写出隔了多久
func TestLocateError_GoIntroduced(t *testing.T) {
	host := &fakeHost{order: []string{shaOld, shaChange, shaLive},
		tree: []string{"atlhyper_master_v2/errorgroups/stack.go", "atlhyper_master_v2/errorgroups/service.go"},
		blame: map[string][]codehost.BlameRange{
			"atlhyper_master_v2/errorgroups/stack.go":   {{StartLine: 1, EndLine: 200, Commit: codehost.Commit{SHA: shaOld, Date: tHist.Add(-time.Hour)}}},
			"atlhyper_master_v2/errorgroups/service.go": {{StartLine: 1, EndLine: 500, Commit: codehost.Commit{SHA: shaChange, Message: "改分组", Date: tHist.Add(24 * time.Hour)}}},
		}}
	first := tHist.Add(48*time.Hour + 3*time.Minute)
	ev := stackEvidence(first,
		model.ErrorStackFrame{Function: "AtlHyper/atlhyper_master_v2/errorgroups.parseStack", File: "/app/atlhyper_master_v2/errorgroups/stack.go", Line: 40},
		model.ErrorStackFrame{Function: "AtlHyper/atlhyper_master_v2/errorgroups.(*Service).Detail", File: "/app/atlhyper_master_v2/errorgroups/service.go", Line: 300},
		model.ErrorStackFrame{Function: "net/http.HandlerFunc.ServeHTTP", File: "/usr/local/go/src/net/http/server.go", Line: 2294})
	v := locate(t, locateFixture(host, ev, twoReleases()), true)
	if v.Primary == nil || v.Primary.RepoPath != "atlhyper_master_v2/errorgroups/stack.go" || v.Frames[2].Class != "lib" {
		t.Fatalf("主位置：%+v %+v", v.Primary, v.Frames)
	}
	o := v.Origin
	if o.Verdict != "introduced" || o.LastChange == nil || o.LastChange.SHA != shaChange || o.LastChange.FrameIndex != 1 ||
		o.LiveSince == nil || o.LiveSince.Basis != "history" || o.LiveSince.Revision != "3333333" || o.GapSeconds == nil || *o.GapSeconds != 180 {
		t.Errorf("新引入：%+v %+v", o, o.LiveSince)
	}
	if len(o.ReleasesBefore) != 1 || o.ReleasesBefore[0].ToRevision != "3333333" || o.ReleasesBefore[0].Commits != 2 || o.ReleasesBefore[0].Workload != "shop/deployment/checkout" {
		t.Errorf("最近的发布：%+v", o.ReleasesBefore)
	}
	// 同一种再打开一次：缓存全命中，不再调 GitHub（真实的缓存层包在假托管外面）
	cached := codehost.NewCachedCodeHost(host)
	l := locateFixture(cached, ev, twoReleases())
	locate(t, l, true)
	before := host.total()
	locate(t, l, true)
	if host.total() != before {
		t.Errorf("第二次打开又调了 %d 次", host.total()-before)
	}
}

// 没有调用栈：日志记的源码位置（到行，写明是日志所在行）；旧版 Agent 不带段上的 code.* 与路由时与现在一样只走这一步
func TestLocateError_LogLocation(t *testing.T) {
	host := &fakeHost{order: []string{shaOld, shaLive}, tree: []string{"internal/checkout/api.go"}, files: map[string]string{"internal/checkout/api.go": "package checkout\n"},
		blame: map[string][]codehost.BlameRange{"internal/checkout/api.go": {{StartLine: 1, EndLine: 90, Commit: codehost.Commit{SHA: shaOld, Date: tHist}}}}}
	ev := errorgroups.CodeEvidence{Namespace: "shop", Service: "checkout", Environment: "dev", FirstSeen: tHist.Add(72 * time.Hour), StackSample: -1,
		Samples: []apm.ErrorSample{{Pod: pod(), CodeFile: "/src/internal/checkout/api.go", CodeLine: 61}}}
	v := locate(t, locateFixture(host, ev, twoReleases()), true)
	if v.Method != model.CodeMethodLogLocation || v.Precision != model.CodePrecisionLine || v.Primary == nil || v.Primary.FrameIndex != -1 ||
		v.Primary.Line != 61 || !slices.Equal(v.Reasons, []string{model.CodeLocNoStack}) {
		t.Errorf("日志的源码位置：%+v %+v", v, v.Primary)
	}
}

// 段上只有函数名（JVM）：到函数、不做新旧判断；对照：都没有时（旧版 Agent）写清每一步为什么不行
func TestLocateError_SpanCodeAndNone(t *testing.T) {
	host := &fakeHost{order: []string{shaOld, shaLive}, tree: []string{"src/main/java/com/example/shop/OwnerController.java"}}
	ev := errorgroups.CodeEvidence{Namespace: "shop", Service: "checkout", Environment: "dev", FirstSeen: tHist, StackSample: -1,
		Samples: []apm.ErrorSample{{Pod: pod(), SpanCodeFunction: "com.example.shop.OwnerController.show"}}}
	v := locate(t, locateFixture(host, ev, twoReleases()), true)
	if v.Method != model.CodeMethodSpanCode || v.Precision != model.CodePrecisionFunction || v.Primary == nil ||
		v.Origin.Verdict != "unknown" || !slices.Equal(v.Origin.Reasons, []string{"location_not_precise"}) {
		t.Errorf("段上的函数：%+v %+v", v, v.Origin)
	}
	ev.Samples = []apm.ErrorSample{{Pod: pod()}}
	v = locate(t, locateFixture(host, ev, twoReleases()), true)
	if v.Method != model.CodeMethodNone || !slices.Equal(v.Reasons, []string{model.CodeLocNoStack, model.CodeLocNoLogLocation, model.CodeLocNoSpanCode, model.CodeLocNoRoute}) {
		t.Errorf("旧版 Agent、都没有：%+v", v)
	}
}

// 按路由搜：搜到的再到线上那个提交的树里核对；限流时说限流（⛔ 不说没找到）
func TestLocateError_SearchAndRateLimit(t *testing.T) {
	host := &fakeHost{order: []string{shaOld, shaLive}, tree: []string{"internal/checkout/routes.go"},
		search: []codehost.CodeSearchResult{{Path: "internal/checkout/routes.go"}, {Path: "internal/gone/old.go"}}}
	ev := errorgroups.CodeEvidence{Namespace: "shop", Service: "checkout", Environment: "dev", FirstSeen: tHist, StackSample: -1,
		Samples: []apm.ErrorSample{{Pod: pod(), Route: "/orders/{id}"}}}
	v := locate(t, locateFixture(host, ev, twoReleases()), true)
	if v.Method != model.CodeMethodSearch || v.Precision != model.CodePrecisionCandidates || len(v.Candidates) != 1 || v.Candidates[0].RepoPath != "internal/checkout/routes.go" {
		t.Errorf("按路由搜：%+v", v)
	}
	host.searchErr = &codehost.RateLimitedError{Resource: codehost.ResourceSearch, RetryAt: tHist}
	v = locate(t, locateFixture(host, ev, twoReleases()), true)
	if v.Method != model.CodeMethodNone || !slices.Contains(v.Reasons, model.CodeLocSearchRateLimited) || slices.Contains(v.Reasons, model.CodeLocSearchNoMatch) {
		t.Errorf("搜索限流：%+v", v.Reasons)
	}
	// 目录树被限流：说限流，帧照旧（按名单）
	host2 := &fakeHost{order: []string{shaOld, shaLive}, treeErr: &codehost.RateLimitedError{Resource: codehost.ResourceCore, RetryAt: tHist}}
	v = locate(t, locateFixture(host2, stackEvidence(tHist, model.ErrorStackFrame{Function: "shop.F", File: "/app/x/y.go", Line: 1, Class: "own"}), twoReleases()), true)
	if !slices.Contains(v.Reasons, model.CodeLocGitHubRateLimited) || v.Frames[0].Match != model.CodeMatchSkipped || v.Frames[0].Class != "own" || v.Primary != nil {
		t.Errorf("目录树限流：%+v", v)
	}
}

// 没有代码来源、没有 traces.read：⛔ 不调 GitHub
func TestLocateError_NoSourceNoContent(t *testing.T) {
	host := &fakeHost{}
	ev := stackEvidence(tHist, model.ErrorStackFrame{Function: "shop.F", File: "/app/x/y.go", Line: 1, Class: "own"})
	l := locateFixture(host, ev, nil)
	l.d.Images = mapImages{} // 认不出仓库
	v := locate(t, l, true)
	if !slices.Contains(v.Reasons, model.CodeLocNoCodeSource) || v.Frames[0].Class != "own" || host.total() != 0 {
		t.Errorf("没有代码来源：%+v %v", v, host.calls)
	}
	v = locate(t, locateFixture(host, ev, nil), false)
	if !slices.Equal(v.Reasons, []string{model.CodeLocContentHidden}) || len(v.Frames) != 0 || host.total() != 0 {
		t.Errorf("没有 traces.read：%+v", v)
	}
}

// 目录树被截断：逐个试读（最多 5 次），找到了算 exact
func TestLocateError_TruncatedTree(t *testing.T) {
	host := &fakeHost{order: []string{shaOld, shaLive}, truncated: true, tree: []string{"README.md"},
		files: map[string]string{"internal/billing/pay.go": "package billing"}}
	ev := stackEvidence(tHist, model.ErrorStackFrame{Function: "shop/internal/billing.Pay", File: "/app/svc/internal/billing/pay.go", Line: 9})
	v := locate(t, locateFixture(host, ev, twoReleases()), true)
	if v.Primary == nil || v.Primary.RepoPath != "internal/billing/pay.go" || !v.TreeTruncated || host.calls["file"] > 5 {
		t.Errorf("截断后试读：%+v %v", v.Primary, host.calls)
	}
}

// 片段：只读这个服务跑过的提交；凭据类文件不给内容；Secret 清单的值替换掉；私有仓库要记审计
func TestSnippet(t *testing.T) {
	host := &fakeHost{order: []string{shaOld, shaLive}, files: map[string]string{
		"internal/checkout/api.go": "package checkout\n\nfunc Pay() {\n\treturn\n}\n",
		"deploy/secret.yaml":       "apiVersion: v1\nkind: Secret\ndata:\n  password: c2VjcmV0\n",
	}}
	l := locateFixture(host, errorgroups.CodeEvidence{}, twoReleases())
	tg := CodeTarget{ClusterID: "cluster-a", Namespace: "shop", Service: "checkout", Env: envPtr("dev")}
	r, err := l.Snippet(context.Background(), tg, "internal/checkout/api.go", 3, 1, 1)
	if err != nil || !r.Private || r.Value.StartLine != 2 || !slices.Equal(r.Value.Lines, []string{"", "func Pay() {", "\treturn"}) || r.Value.TotalLines != 5 ||
		!strings.HasSuffix(r.Value.URL, "#L2-L4") {
		t.Fatalf("片段：%+v %v", r, err)
	}
	if r, _ := l.Snippet(context.Background(), tg, "deploy/secret.yaml", 4, 0, 0); !r.Value.Redacted || strings.Contains(strings.Join(r.Value.Lines, ""), "c2VjcmV0") {
		t.Errorf("Secret 清单：%+v", r.Value)
	}
	before := host.calls["file"]
	if r, _ := l.Snippet(context.Background(), tg, "deploy/.env", 1, 0, 0); r.Value.Withheld != "credential_file" || host.calls["file"] != before {
		t.Errorf("凭据类文件：%+v", r.Value)
	}
	tg.Revision = "1111111"
	if _, err := l.Snippet(context.Background(), tg, "internal/checkout/api.go", 1, 0, 0); err != nil {
		t.Errorf("版本历史里的提交：%v", err)
	}
	tg.Revision = "9999999"
	if _, err := l.Snippet(context.Background(), tg, "internal/checkout/api.go", 1, 0, 0); !errors.Is(err, ErrRevisionUnknown) {
		t.Errorf("没跑过的提交：%v", err)
	}
	tg.Revision = ""
	if _, err := l.Snippet(context.Background(), tg, "../etc/passwd", 1, 0, 0); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("路径：%v", err)
	}
	tg.Service = "nope"
	if _, err := l.Snippet(context.Background(), tg, "a.go", 1, 0, 0); !errors.Is(err, ErrServiceNotFound) {
		t.Errorf("没见过的服务：%v", err)
	}
}

// 一个提交改了什么（凭据类文件不给改动）；修改历史每条带随哪次发布上线
func TestCommitDetailAndPathHistory(t *testing.T) {
	host := &fakeHost{order: []string{shaOld, shaChange, shaLive}}
	l := locateFixture(host, errorgroups.CodeEvidence{}, twoReleases())
	tg := CodeTarget{ClusterID: "cluster-a", Namespace: "shop", Service: "checkout", Env: envPtr("dev")}
	c, err := l.CommitDetail(context.Background(), tg, shaChange)
	if err != nil || c.Value.Title != "修一处" || len(c.Value.Files) != 2 || c.Value.Files[1].Withheld != "credential_file" || c.Value.Files[1].Patch != "" ||
		c.Value.FilesTotal == nil || *c.Value.FilesTotal != 2 {
		t.Fatalf("提交：%+v %v", c, err)
	}
	h, err := l.PathHistory(context.Background(), tg, "internal/checkout", 10)
	if err != nil || len(h.Value.Items) != 3 {
		t.Fatalf("修改历史：%+v %v", h, err)
	}
	basis := map[string]string{}
	for _, it := range h.Value.Items {
		basis[it.SHA[:1]] = it.LiveBasis + "@" + it.LiveRevision
	}
	if basis["3"] != "history@3333333" || basis["2"] != "history@3333333" || basis["1"] != "before_history@" {
		t.Errorf("随哪次发布上线：%v", basis)
	}
}

// 打开一种错误的代码位置：互不相干的几样一起问代码托管，等的是最长的那一串，不是全部加起来
func TestLocateError_AsksTogether(t *testing.T) {
	files := []string{"shop/cart.go", "shop/order.go", "shop/pay.go"}
	host := &fakeHost{cost: 40 * time.Millisecond, order: []string{shaOld, shaChange, shaLive}, tree: files, files: map[string]string{}, blame: map[string][]codehost.BlameRange{}}
	var stack []model.ErrorStackFrame
	for _, f := range files {
		host.files[f] = "package shop\n"
		host.blame[f] = []codehost.BlameRange{{StartLine: 1, EndLine: 100, Commit: codehost.Commit{SHA: shaChange, Date: tHist.Add(time.Hour)}}}
		stack = append(stack, model.ErrorStackFrame{Function: "shop.F", File: "/app/" + f, Line: 20, Class: "own"})
	}
	ev := stackEvidence(tHist.Add(72*time.Hour), stack...)
	ev.EpisodeStart = tHist.Add(96 * time.Hour)
	l := locateFixture(host, ev, twoReleases())
	start := time.Now()
	v, err := l.LocateError(context.Background(), ErrorQuery{ClusterID: "cluster-a", CanReadContent: true, EpisodeReleases: true})
	took := time.Since(start)
	if err != nil || v.Primary == nil || len(v.Origin.Lines) != 3 || v.Origin.LastChange == nil {
		t.Fatalf("%v %+v", err, v)
	}
	one := time.Duration(host.total()) * host.cost
	t.Logf("每次 40 毫秒、共 %d 次：一起问用了 %v，一次等一次要 %v", host.total(), took.Round(time.Millisecond), one)
	if took > one*2/3 {
		t.Errorf("用了 %v", took)
	}
}

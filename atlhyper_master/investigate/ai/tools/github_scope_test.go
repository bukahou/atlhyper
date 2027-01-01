package tools

import (
	"context"
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
)

// fakeRepoGitHub 记录可见性查询次数与文件读取
type fakeRepoGitHub struct {
	codehost.CodeHost
	private  map[string]bool // 小写 owner/repo → 是否私有；不在表里 = 查询失败
	queries  int
	reads    int
	contents string
}

// ResolveCommit 按仓库读不给提交时解析默认分支的最新提交
func (f *fakeRepoGitHub) ResolveCommit(context.Context, string, string) (string, error) {
	return "0123456789abcdef0123456789abcdef01234567", nil
}

func (f *fakeRepoGitHub) IsPrivateRepo(_ context.Context, repo string) (bool, error) {
	f.queries++
	p, ok := f.private[strings.ToLower(repo)]
	if !ok {
		return false, errors.New("404 Not Found")
	}
	return p, nil
}

func (f *fakeRepoGitHub) ReadFile(_ context.Context, _, _, _ string) (*codehost.File, error) {
	f.reads++
	return &codehost.File{Content: f.contents}, nil
}

func newScopeFake() *fakeRepoGitHub {
	return &fakeRepoGitHub{private: map[string]bool{
		"owner/public-repo":  false,
		"owner/private-repo": true,
		"owner/allowed-repo": true,
	}}
}

func TestGitHubRepoScope_Check(t *testing.T) {
	gh := newScopeFake()
	scope := NewGitHubRepoScope(gh, []string{"Owner/Allowed-Repo"})
	ctx := context.Background()

	if err := scope.Check(ctx, "owner/public-repo"); err != nil {
		t.Errorf("公开仓库应放行：%v", err)
	}
	if err := scope.Check(ctx, "owner/private-repo"); err == nil || !strings.Contains(err.Error(), "私有") {
		t.Errorf("不在白名单的私有仓库应拒绝：%v", err)
	}
	if err := scope.Check(ctx, "OWNER/allowed-repo"); err != nil {
		t.Errorf("白名单里的私有仓库应放行（大小写不敏感）：%v", err)
	}
	if err := scope.Check(ctx, "owner/unknown"); err == nil {
		t.Error("确认不了可见性时应拒绝")
	}
}

func TestGitHubRepoScope_RejectsMalformedNamesWithoutQuery(t *testing.T) {
	gh := newScopeFake()
	scope := NewGitHubRepoScope(gh, nil)
	for _, repo := range []string{"", "owner", "owner/repo/extra", "../x", "owner/..", "owner/.", "own er/repo", "owner/repo?x=1"} {
		if err := scope.Check(context.Background(), repo); err == nil {
			t.Errorf("仓库名 %q 应被拒绝", repo)
		}
	}
	if gh.queries != 0 {
		t.Errorf("格式不对的仓库名不应发起查询，got %d 次", gh.queries)
	}
}

func TestGitHubRepoScope_CachesVisibility(t *testing.T) {
	gh := newScopeFake()
	scope := NewGitHubRepoScope(gh, nil)
	for i := 0; i < 3; i++ {
		_ = scope.Check(context.Background(), "owner/public-repo")
	}
	if gh.queries != 1 {
		t.Errorf("可见性应缓存，got %d 次查询", gh.queries)
	}
}

// 读文件工具：范围外不读（返回错误）；读到的 Secret 清单被脱敏
func TestGitHubReadFile_ScopeAndRedaction(t *testing.T) {
	gh := newScopeFake()
	gh.contents = "kind: Secret\ndata:\n  PASSWORD: aHVudGVyMg==\n"
	reg := toolkit.NewRegistry()
	reg.Register(codeTools(gh, NewGitHubRepoScope(gh, nil), nil)...)
	ctx := context.Background()
	allow := func(string) bool { return true }

	_, err := execTool(ctx, reg, "c1", allow, "code_read_file", `{"repo":"owner/private-repo","path":"secret.yaml"}`)
	if gh.reads != 0 || err == nil || !strings.Contains(err.Error(), "私有") {
		t.Errorf("私有仓库不应读取：reads=%d err=%v", gh.reads, err)
	}

	raw, err := execTool(ctx, reg, "c1", allow, "code_read_file", `{"repo":"owner/public-repo","path":"secret.yaml"}`)
	out, record, _ := toolkit.SplitRecord(raw)
	if strings.Contains(record, "PASSWORD") || !strings.Contains(record, "owner/public-repo @ 0123456（仓库默认分支）· secret.yaml") {
		t.Errorf("步骤只记读了什么：%q", record)
	}
	if err != nil || gh.reads != 1 || strings.Contains(out, "aHVudGVyMg==") || !strings.Contains(out, "<redacted>") {
		t.Errorf("公开仓库可读但 Secret 值要脱敏：reads=%d err=%v out=%q", gh.reads, err, out)
	}
}

type fakeCodeSources []model.ServiceCodeSource

func (f fakeCodeSources) ServiceSources(_ context.Context, _, namespace, name string, env *string) ([]model.ServiceCodeSource, error) {
	var named, rows []model.ServiceCodeSource
	for _, r := range f {
		if r.Namespace == namespace && r.Service == name {
			named = append(named, r)
			if env == nil || r.Environment == *env {
				rows = append(rows, r)
			}
		}
	}
	switch {
	case len(named) == 0:
		return nil, codelocate.ErrServiceNotFound
	case len(rows) == 0:
		return nil, &codelocate.ServiceEnvError{Kind: codelocate.ErrEnvironmentUnknown, Environments: []codelocate.ServiceEnvironment{{Environment: named[0].Environment}}}
	}
	return rows, nil
}

// 代码来源：按服务（与环境）挑出那几行；读不了的仓库不写名字（与 GitHub 工具的仓库范围一致）、能读的照写；没见过时说没见过
func TestCodeSourceTool(t *testing.T) {
	live := model.CodeLive{Pods: 1, Revisions: []model.CodeLiveRevision{{Revision: "1111111", Short: "1111111", Pods: 1, Basis: "image"}}}
	src := fakeCodeSources{
		{Namespace: "shop", Service: "api", Environment: "dev", State: "found", Repo: "owner/public-repo", RepoURL: "https://github.com/owner/public-repo",
			RepoBasis: "image", Readable: model.CodeReadableOK, Live: live, Missing: []string{}, Hints: []string{}},
		{Namespace: "shop", Service: "api", Environment: "prod", State: "found", Repo: "owner/private-repo", RepoURL: "https://github.com/owner/private-repo",
			RepoBasis: "registration", Readable: model.CodeReadablePrivateNotAllowed, Live: live, Missing: []string{}, Hints: []string{},
			Conflict: &model.CodeSourceConflict{Registered: model.CodeRepoClaim{Repo: "owner/private-repo"}}},
	}
	reg := toolkit.NewRegistry()
	reg.Register(codeSourceTool(src))
	ctx := context.Background()
	allow := func(string) bool { return true }
	out, err := execTool(ctx, reg, "c1", allow, "code_source", `{"namespace":"shop","service":"api","environment":"dev"}`)
	if err != nil || !strings.Contains(out, "owner/public-repo") || !strings.Contains(out, `"basis":"image"`) || strings.Contains(out, "prod") {
		t.Errorf("按环境挑、写仓库与依据：%q %v", out, err)
	}
	out, err = execTool(ctx, reg, "c1", allow, "code_source", `{"namespace":"shop","service":"api"}`)
	if err != nil || !strings.Contains(out, "owner/public-repo") || strings.Contains(out, "private-repo") || !strings.Contains(out, "private_not_allowed") {
		t.Errorf("不分环境时两行；读不了的不写仓库名：%q %v", out, err)
	}
	out, err = execTool(ctx, reg, "c1", allow, "code_source", `{"namespace":"shop","service":"cart"}`)
	if !errors.Is(err, toolkit.ErrNotFound) || !strings.Contains(err.Error(), "没见过") {
		t.Errorf("没见过的服务：%q %v", out, err)
	}
	if _, err := execTool(ctx, reg, "c1", func(string) bool { return false }, "code_source", `{"namespace":"shop","service":"api"}`); !errors.Is(err, toolkit.ErrPermissionDenied) {
		t.Errorf("要 code.read：%v", err)
	}
}

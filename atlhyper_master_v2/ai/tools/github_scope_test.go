package tools

import (
	"AtlHyper/atlhyper_master_v2/ai/llm"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/database"
	"context"
	"errors"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master_v2/github"
)

// fakeRepoGitHub 记录可见性查询次数与文件读取
type fakeRepoGitHub struct {
	github.Client
	private  map[string]bool // 小写 owner/repo → 是否私有；不在表里 = 查询失败
	queries  int
	reads    int
	contents string
}

func (f *fakeRepoGitHub) IsPrivateRepo(_ context.Context, repo string) (bool, error) {
	f.queries++
	p, ok := f.private[strings.ToLower(repo)]
	if !ok {
		return false, errors.New("404 Not Found")
	}
	return p, nil
}

func (f *fakeRepoGitHub) ReadFile(_ context.Context, _, _, _ string) (string, error) {
	f.reads++
	return f.contents, nil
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
	reg.Register(githubTools(gh, NewGitHubRepoScope(gh, nil), nil)...)
	ctx := context.Background()
	allow := func(string) bool { return true }

	_, err := reg.Execute(ctx, "c1", allow, &llm.ToolCall{Name: "github_read_file", Params: `{"repo":"owner/private-repo","path":"secret.yaml"}`})
	if gh.reads != 0 || err == nil || !strings.Contains(err.Error(), "私有") {
		t.Errorf("私有仓库不应读取：reads=%d err=%v", gh.reads, err)
	}

	out, err := reg.Execute(ctx, "c1", allow, &llm.ToolCall{Name: "github_read_file", Params: `{"repo":"owner/public-repo","path":"secret.yaml"}`})
	if err != nil || gh.reads != 1 || strings.Contains(out, "aHVudGVyMg==") || !strings.Contains(out, "<redacted>") {
		t.Errorf("公开仓库可读但 Secret 值要脱敏：reads=%d err=%v out=%q", gh.reads, err, out)
	}
}

type fakeRepoServices []database.RepoService

func (f fakeRepoServices) ListRepoServices(context.Context) ([]database.RepoService, error) {
	return f, nil
}

// 按服务找仓库：只列登记了、且在可读范围内的；没有登记时说没有
func TestGitHubReposForService(t *testing.T) {
	gh := newScopeFake()
	reg := toolkit.NewRegistry()
	reg.Register(githubTools(gh, NewGitHubRepoScope(gh, nil), fakeRepoServices{
		{Repo: "owner/public-repo", Namespace: "shop", Service: "api"},
		{Repo: "owner/private-repo", Namespace: "shop", Service: "api"},
		{Repo: "owner/public-repo", Namespace: "shop", Service: "web"},
	})...)
	ctx := context.Background()
	allow := func(string) bool { return true }

	out, err := reg.Execute(ctx, "c1", allow, &llm.ToolCall{Name: "github_repos_for_service", Params: `{"namespace":"shop","service":"api"}`})
	if err != nil || !strings.Contains(out, "owner/public-repo") || strings.Contains(out, "owner/private-repo") {
		t.Errorf("只列可读的仓库：%q %v", out, err)
	}
	out, err = reg.Execute(ctx, "c1", allow, &llm.ToolCall{Name: "github_repos_for_service", Params: `{"namespace":"shop","service":"cart"}`})
	if err != nil || !strings.Contains(out, "没有登记") {
		t.Errorf("没有登记时应说明：%q %v", out, err)
	}
}

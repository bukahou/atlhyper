package tools

import (
	"context"
	"fmt"
	"slices"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master_v2/ai/toolbase/scrub"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/github"
	"AtlHyper/common/truncate"
)

const (
	defaultGitHubBranch = "main"
	maxFileRunes        = 10000
	maxRecentCommits    = 30
)

// 不知道仓库时先用 github_repos_for_service 按服务找
type githubReadFileParams struct {
	Repo   string `json:"repo" jsonschema:"仓库全名 owner/repo（不知道时先用 github_repos_for_service）"`
	Path   string `json:"path" jsonschema:"文件路径，相对于仓库根目录"`
	Branch string `json:"branch,omitempty" jsonschema:"分支名（不填为 main）"`
}

type githubSearchParams struct {
	Repo  string `json:"repo" jsonschema:"仓库全名 owner/repo（不知道时先用 github_repos_for_service）"`
	Query string `json:"query" jsonschema:"搜索关键字（GitHub 代码搜索语法）"`
}

type githubCommitsParams struct {
	Repo  string `json:"repo" jsonschema:"仓库全名 owner/repo（不知道时先用 github_repos_for_service）"`
	Limit int    `json:"limit,omitempty" jsonschema:"返回最近 N 条（不填为 10）"`
}

type githubReposForServiceParams struct {
	Namespace string `json:"namespace" jsonschema:"服务所在的命名空间"`
	Service   string `json:"service" jsonschema:"服务名"`
}

// githubTools 只读、只在仓库范围内（公开仓库，或列入白名单的私有仓库）
func githubTools(client github.Client, scope *GitHubRepoScope, repoServices RepoServiceLister) []*toolkit.Tool {
	check := func(ctx context.Context, repo string) error {
		if scope == nil {
			return fmt.Errorf("GitHub 工具未配置仓库范围，拒绝读取")
		}
		return scope.Check(ctx, repo)
	}
	return []*toolkit.Tool{
		toolkit.MustDefine(toolkit.Spec[githubReposForServiceParams]{
			Name:        "github_repos_for_service",
			Description: "查一个服务对应的 GitHub 仓库（管理员在「设置 · GitHub」里登记的）。要看某个服务的代码、提交时先用它找仓库；只列能读的仓库。",
			Permission:  toolkit.PermCodeRead,
			Sensitivity: toolkit.S0Shape,
			Handler: func(ctx context.Context, _ string, p githubReposForServiceParams) (string, error) {
				return reposForService(ctx, repoServices, check, p)
			},
		}),
		toolkit.MustDefine(toolkit.Spec[githubReadFileParams]{
			Name: "github_read_file",
			Description: fmt.Sprintf("读取关联 GitHub 仓库里的文件（超过 %d 个字符截断；Kubernetes Secret 清单里的值与疑似凭据会替换成 %s…>）。分析代码或配置时用。",
				maxFileRunes, scrub.PlaceholderPrefix),
			Permission: toolkit.PermCodeRead, // 能读哪些仓库另由仓库范围限定
			// 公认的凭据类文件（按文件名）整份是凭据档：各通道的上限都拦下它；其余是代码（内容档）
			Cases: []toolkit.AccessCase{
				{Match: credentialFileParam("path"), Access: toolkit.Access{Permission: toolkit.PermCodeRead, Sensitivity: toolkit.S2Credential},
					Label: toolkit.LabelCredentialFile, Instead: insteadOfCredentialFile()},
				{Access: toolkit.Access{Permission: toolkit.PermCodeRead, Sensitivity: toolkit.S1Content}, Label: toolkit.LabelCode},
			},
			Handler: func(ctx context.Context, _ string, p githubReadFileParams) (string, error) {
				if err := check(ctx, p.Repo); err != nil {
					return "", err
				}
				content, err := client.ReadFile(ctx, p.Repo, p.Path, orDefaultString(p.Branch, defaultGitHubBranch))
				if err != nil {
					return "", fmt.Errorf("读取文件失败: %w", err)
				}
				content = redactSecretManifests(content)
				if clipped := truncate.Runes(content, maxFileRunes, ""); len(clipped) < len(content) {
					content = clipped + fmt.Sprintf("\n... (truncated, total %d bytes)", len(content))
				}
				return content, nil
			},
		}),
		toolkit.MustDefine(toolkit.Spec[githubSearchParams]{
			Name:        "github_search_code",
			Description: "在关联 GitHub 仓库里搜索代码（关键字、类名、函数名）。找某段逻辑在哪里时用。",
			Permission:  toolkit.PermCodeRead,
			Sensitivity: toolkit.S1Content,
			Label:       toolkit.LabelCode,
			Handler: func(ctx context.Context, _ string, p githubSearchParams) (string, error) {
				if err := check(ctx, p.Repo); err != nil {
					return "", err
				}
				results, err := client.SearchCode(ctx, p.Repo, p.Query)
				if err != nil {
					return "", fmt.Errorf("搜索代码失败: %w", err)
				}
				if len(results) == 0 {
					return fmt.Sprintf("仓库 '%s' 里没有匹配 '%s' 的代码", p.Repo, p.Query), nil
				}
				return marshal(map[string]any{"repo": p.Repo, "query": p.Query, "results": results, "count": len(results)})
			},
		}),
		toolkit.MustDefine(toolkit.Spec[githubCommitsParams]{
			Name:        "github_recent_commits",
			Description: fmt.Sprintf("查看仓库 %s 分支最近的提交。了解最近的代码变更时用。", defaultGitHubBranch),
			Permission:  toolkit.PermCodeRead,
			Sensitivity: toolkit.S1Content, // 提交说明与作者名
			Label:       toolkit.LabelCode,
			Refine: func(s *jsonschema.Schema) {
				s.Properties["limit"].Minimum = ptr(1.0)
				s.Properties["limit"].Maximum = ptr(float64(maxRecentCommits))
			},
			Handler: func(ctx context.Context, _ string, p githubCommitsParams) (string, error) {
				if err := check(ctx, p.Repo); err != nil {
					return "", err
				}
				commits, err := client.ListCommits(ctx, p.Repo, defaultGitHubBranch, orDefault(p.Limit, 10))
				if err != nil {
					return "", fmt.Errorf("获取提交记录失败: %w", err)
				}
				if len(commits) == 0 {
					return fmt.Sprintf("仓库 '%s' 没有提交记录", p.Repo), nil
				}
				return marshal(map[string]any{"repo": p.Repo, "commits": commits, "count": len(commits)})
			},
		}),
	}
}

// reposForService 登记里对应这个服务的仓库，只留仓库范围允许读的
func reposForService(ctx context.Context, repoServices RepoServiceLister, check func(context.Context, string) error, p githubReposForServiceParams) (string, error) {
	if repoServices == nil {
		return "没有登记仓库与服务的对应（在「设置 · GitHub」里登记）", nil
	}
	all, err := repoServices.ListRepoServices(ctx)
	if err != nil {
		return "", fmt.Errorf("读取仓库与服务的对应失败: %w", err)
	}
	repos := []string{}
	for _, m := range all {
		if m.Namespace != p.Namespace || m.Service != p.Service || slices.Contains(repos, m.Repo) {
			continue
		}
		if check(ctx, m.Repo) == nil {
			repos = append(repos, m.Repo)
		}
	}
	if len(repos) == 0 {
		return fmt.Sprintf("服务 %s/%s 没有登记对应的仓库（或登记的仓库不在可读范围内）", p.Namespace, p.Service), nil
	}
	return marshal(map[string]any{"namespace": p.Namespace, "service": p.Service, "repos": repos})
}

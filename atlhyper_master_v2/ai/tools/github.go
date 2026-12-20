package tools

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_master_v2/ai/toolbase/scrub"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/codehost"
	"AtlHyper/atlhyper_master_v2/codelocate/redact"
	"AtlHyper/common/truncate"
)

const (
	defaultGitHubBranch = "main"
	maxFileRunes        = 10000
)

type githubReadFileParams struct {
	Repo   string `json:"repo" jsonschema:"仓库全名 owner/repo"`
	Path   string `json:"path" jsonschema:"文件路径，相对于仓库根目录"`
	Branch string `json:"branch,omitempty" jsonschema:"分支名（不填为 main）"`
}

type githubSearchParams struct {
	Repo  string `json:"repo" jsonschema:"仓库全名 owner/repo"`
	Query string `json:"query" jsonschema:"搜索关键字（GitHub 代码搜索语法）"`
}

// reposForServiceHint 不知道仓库全名时先查代码来源（清单上有 code_source 才点名）
var reposForServiceHint = toolkit.Mention{Tools: []string{codeSourceToolName}, Text: "不知道仓库全名或线上跑的是哪个提交时先用 %s 按服务查。"}

// githubTools 只读、只在仓库范围内（公开仓库，或列入白名单的私有仓库）
func githubTools(client codehost.CodeHost, scope *GitHubRepoScope) []*toolkit.Tool {
	check := func(ctx context.Context, repo string) error {
		if scope == nil {
			return fmt.Errorf("GitHub 工具未配置仓库范围，拒绝读取")
		}
		return scope.Check(ctx, repo)
	}
	return []*toolkit.Tool{
		toolkit.MustDefine(toolkit.Spec[githubReadFileParams]{
			Name: "github_read_file",
			Description: fmt.Sprintf("读取关联 GitHub 仓库里的文件（超过 %d 个字符截断；Kubernetes Secret 清单里的值与疑似凭据会替换成 %s…>）。分析代码或配置时用。",
				maxFileRunes, scrub.PlaceholderPrefix),
			Mentions:   []toolkit.Mention{reposForServiceHint},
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
				file, err := client.ReadFile(ctx, p.Repo, p.Path, orDefaultString(p.Branch, defaultGitHubBranch))
				if err != nil {
					return "", fmt.Errorf("读取文件失败: %w", err)
				}
				content := redact.SecretManifests(file.Content)
				if clipped := truncate.Runes(content, maxFileRunes, ""); len(clipped) < len(content) {
					content = clipped + fmt.Sprintf("\n... (truncated, total %d bytes)", len(content))
				}
				return content, nil
			},
		}),
		toolkit.MustDefine(toolkit.Spec[githubSearchParams]{
			Name:        "github_search_code",
			Description: "在关联 GitHub 仓库里搜索代码（关键字、类名、函数名）。找某段逻辑在哪里时用。",
			Mentions:    []toolkit.Mention{reposForServiceHint},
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
		recentCommitsTool(client, check),
		readCommitTool(client, check),
	}
}

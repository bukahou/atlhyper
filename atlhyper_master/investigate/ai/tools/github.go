package tools

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
)

type githubSearchParams struct {
	Repo  string `json:"repo" jsonschema:"仓库全名 owner/repo"`
	Query string `json:"query" jsonschema:"搜索关键字（GitHub 代码搜索语法）"`
}

// codeTools 读代码的工具：只读、只在仓库范围内（公开仓库，或列入白名单的私有仓库）；按服务读的另限这个服务的代码来源。
// locator 为 nil（没接上定位到代码）时按服务读与定位错误的工具照样注册，调用时说没接上
func codeTools(client codehost.CodeHost, scope *GitHubRepoScope, locator CodeLocator) []*toolkit.Tool {
	check := func(ctx context.Context, repo string) error {
		if scope == nil {
			return fmt.Errorf("代码工具未配置仓库范围，拒绝读取")
		}
		return scope.Check(ctx, repo)
	}
	e := codeEnv{host: client, check: check, locator: locator}
	return []*toolkit.Tool{
		codeLocateErrorTool(e),
		codeReadFileTool(e),
		codeHistoryTool(e),
		readCommitTool(e),
		recentCommitsTool(e),
		codeCompareTool(e),
		codeFindPathsTool(e),
		searchCodeTool(e),
	}
}

func searchCodeTool(e codeEnv) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[githubSearchParams]{
		Name: searchCodeToolName,
		Description: "在 GitHub 仓库里搜代码（关键字、类名、函数名、路由）。GitHub 只搜默认分支、每分钟最多 10 次：" +
			"搜到的是默认分支上的位置（结果标 branch: default），可能与线上跑的提交不同，要看线上的代码按服务读。找某段逻辑在哪里时用。",
		Mentions:    []toolkit.Mention{codeSourceHint, {Tools: []string{codeFindPathsToolName}, Text: "知道文件名、要找它在线上那个提交里的位置时用 %s。"}},
		Permission:  toolkit.PermCodeRead,
		Sensitivity: toolkit.S1Content,
		Label:       toolkit.LabelCode,
		Handler: codeTool(func(ctx context.Context, _ string, p githubSearchParams) (string, error) {
			if err := e.check(ctx, p.Repo); err != nil {
				return "", err
			}
			results, err := e.host.SearchCode(ctx, p.Repo, p.Query)
			if err != nil {
				return "", codeReadError(err)
			}
			if len(results) == 0 {
				return fmt.Sprintf("仓库 '%s' 的默认分支里没有匹配 '%s' 的代码", p.Repo, p.Query), nil
			}
			return marshal(map[string]any{"repo": p.Repo, "query": p.Query, "branch": "default", "results": results, "count": len(results)})
		}),
	})
}

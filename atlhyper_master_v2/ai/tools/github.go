package tools

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"AtlHyper/atlhyper_master_v2/ai/toolbase/scrub"
	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/codechanges"
	"AtlHyper/atlhyper_master_v2/github"
	"AtlHyper/common/truncate"
	"AtlHyper/model_v3/cluster"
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

type githubReposForServiceParams struct {
	Namespace string `json:"namespace" jsonschema:"服务所在的命名空间"`
	Service   string `json:"service" jsonschema:"服务名"`
	// Environment 说明与上限见 environmentProp
	Environment string `json:"environment,omitempty"`
}

// reposForServiceHint 不知道仓库全名时先按服务找（清单上有 github_repos_for_service 才点名）
var reposForServiceHint = toolkit.Mention{Tools: []string{"github_repos_for_service"}, Text: "不知道仓库全名时先用 %s 按服务找。"}

// githubTools 只读、只在仓库范围内（公开仓库，或列入白名单的私有仓库）
// snapshots 用来按服务名对应规则认工作负载（与代码改动同一个规则）；为 nil 时只按名字对
func githubTools(client github.Client, scope *GitHubRepoScope, repoServices RepoServiceLister, snapshots SnapshotReader) []*toolkit.Tool {
	check := func(ctx context.Context, repo string) error {
		if scope == nil {
			return fmt.Errorf("GitHub 工具未配置仓库范围，拒绝读取")
		}
		return scope.Check(ctx, repo)
	}
	return []*toolkit.Tool{
		toolkit.MustDefine(toolkit.Spec[githubReposForServiceParams]{
			Name:        "github_repos_for_service",
			Description: "查一个服务对应的 GitHub 仓库（管理员在「设置 · GitHub」里登记的）。服务名写链路里的名字或 K8s 的名字都行（认到同一个工作负载就对得上）。要看某个服务的代码、提交时先用它找仓库；只列能读的仓库。",
			Permission:  toolkit.PermCodeRead,
			Sensitivity: toolkit.S0Shape,
			Refine:      environmentProp,
			Handler: func(ctx context.Context, clusterID string, p githubReposForServiceParams) (string, error) {
				return reposForService(ctx, repoServices, snapshotOf(snapshots, clusterID), check, p)
			},
		}),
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

// snapshotOf 集群的最新快照；没有依赖、没有或读不到时为 nil
func snapshotOf(snapshots SnapshotReader, clusterID string) *cluster.ClusterSnapshot {
	if snapshots == nil {
		return nil
	}
	snap, err := snapshots.GetSnapshot(clusterID)
	if err != nil {
		return nil
	}
	return snap
}

// reposForService 登记里对应这个服务的仓库（对应规则与代码改动同一个：codechanges.ReposForService），只留仓库范围允许读的。
// 对不上时如实说：按什么没对上、这个命名空间登记了哪些服务；对上了但都不可读时说不可读（⛔ 不列不可读的仓库名）
func reposForService(ctx context.Context, repoServices RepoServiceLister, snap *cluster.ClusterSnapshot, check func(context.Context, string) error, p githubReposForServiceParams) (string, error) {
	if repoServices == nil {
		return "没有登记仓库与服务的对应（在「设置 · GitHub」里登记）", nil
	}
	all, err := repoServices.ListRepoServices(ctx)
	if err != nil {
		return "", fmt.Errorf("读取仓库与服务的对应失败: %w", err)
	}
	matched := codechanges.ReposForService(all, snap, p.Namespace, p.Service, envFilter(p.Environment), "")
	repos := []string{}
	for _, repo := range matched {
		if check(ctx, repo) == nil {
			repos = append(repos, repo)
		}
	}
	if len(repos) > 0 {
		return marshal(map[string]any{"namespace": p.Namespace, "service": p.Service, "repos": repos})
	}
	if len(matched) > 0 {
		return fmt.Sprintf("服务 %s/%s 登记了 %d 个仓库，但都不在可读范围内（私有且不在可读名单里，或确认不了可见性）", p.Namespace, p.Service, len(matched)), nil
	}
	how := "按名字、按认到的工作负载都没对上"
	if snap == nil {
		how = "按名字没对上；读不到集群快照，没能按工作负载对（链路名与 K8s 名不同时会这样）"
	}
	var names []string
	for _, m := range all {
		if m.Namespace == p.Namespace && !slices.Contains(names, m.Service) {
			names = append(names, m.Service)
		}
	}
	registered := "这个命名空间里没有登记任何服务"
	if len(names) > 0 {
		slices.Sort(names)
		registered = "这个命名空间里登记了的服务：" + strings.Join(names, "、")
	}
	return fmt.Sprintf("服务 %s/%s 没有登记对应的仓库（%s）；%s", p.Namespace, p.Service, how, registered), nil
}

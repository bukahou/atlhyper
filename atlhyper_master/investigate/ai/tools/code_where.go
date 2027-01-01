package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
)

// 读代码的工具名（提示词、MCP 的核对按这一份）
const (
	codeLocateErrorToolName = "code_locate_error"
	CodeReadFileToolName    = "code_read_file"
	CodeHistoryToolName     = "code_history"
	codeCompareToolName     = "code_compare"
	codeFindPathsToolName   = "code_find_paths"
	searchCodeToolName      = "github_search_code"
	recentCommitsToolName   = "github_recent_commits"
)

// CodeToolNames 读代码的全部工具（都要 code.read、内容档；MCP 不开放）
var CodeToolNames = []string{codeSourceToolName, codeLocateErrorToolName, CodeReadFileToolName, CodeHistoryToolName,
	ReadCommitToolName, recentCommitsToolName, codeCompareToolName, codeFindPathsToolName, searchCodeToolName}

// CodeLocator 定位到代码（codelocate.Locator 满足）：按服务问的工具只经它认仓库与提交（与页面的片段接口同一条规则）
type CodeLocator interface {
	LocateError(ctx context.Context, q codelocate.ErrorQuery) (*model.ErrorCodeView, error)
	Resolve(ctx context.Context, t codelocate.CodeTarget) (codelocate.ResolvedCode, error)
	PathHistory(ctx context.Context, t codelocate.CodeTarget, path string, limit int) (*codelocate.CodeRead[model.CodePathHistory], error)
}

// codeWhere 读哪份代码：按服务（namespace + service：这个服务的代码来源，默认线上跑的提交）或按仓库（repo：默认分支），只给一种
type codeWhere struct {
	Namespace string `json:"namespace,omitempty" jsonschema:"按服务读：服务的命名空间（链路里的 service.namespace；给 K8s Service 名时是它的 K8s 命名空间），与 service 一起给"`
	Service   string `json:"service,omitempty" jsonschema:"按服务读：服务名（链路里的服务名，或 K8s Service 的名字）；读这个服务的代码来源，不给 revision 时读它线上跑的提交"`
	// Environment 说明与上限见 environmentProp
	Environment string `json:"environment,omitempty"`
	Repo        string `json:"repo,omitempty" jsonschema:"按仓库读：仓库全名 owner/repo，不给 revision 时读默认分支；与 service 只给一种"`
	Revision    string `json:"revision,omitempty" jsonschema:"提交号（7–40 位十六进制）；按服务读时必须是这个服务线上或跑过的提交"`
}

// codeWhereProps 定位参数的约束（提交号的格式、环境）
func codeWhereProps(s *jsonschema.Schema) {
	s.Properties["revision"].Pattern = shaParamPattern
	environmentProp(s)
	s.Properties["environment"].Description = "按服务读时看哪个环境（deployment.environment.name）；不填时：只有一个环境、或几个环境跑同一个提交就直接读，几个环境跑的不一样时会列出来让你选"
}

// codeAt 读到哪：仓库、完整提交号、怎么认的
type codeAt struct {
	Repo, SHA string
	// From 这个提交是怎么来的：live = 服务线上跑的；given = 给的；default_branch = 仓库默认分支
	From string
	// Target 按服务读时认到的服务与环境（修改历史要按它取「随哪次发布上线」）；按仓库读时为 nil
	Target *codelocate.CodeTarget
}

// environment 按服务读时认到的环境；按仓库读、没报环境为空串
func (a codeAt) environment() string {
	if a.Target == nil || a.Target.Env == nil {
		return ""
	}
	return *a.Target.Env
}

// noteEnvironment 结果里写明用的是哪个环境（随哪次发布上线按这个环境的版本历史算）
func (a codeAt) noteEnvironment(out map[string]any) {
	if env := a.environment(); env != "" {
		out["environment"] = env
	}
}

const (
	codeAtLive          = "live"
	codeAtGiven         = "given"
	codeAtDefaultBranch = "default_branch"
)

// codeEnv 读代码要的依赖
type codeEnv struct {
	host    codehost.CodeHost
	check   func(context.Context, string) error // 仓库范围（按仓库读时）
	locator CodeLocator
}

// where 认出读哪个仓库的哪个提交：按服务经定位到代码认（只读这个服务的代码来源），按仓库先过仓库范围
func (e codeEnv) where(ctx context.Context, clusterID string, w codeWhere) (codeAt, error) {
	switch {
	case (w.Service != "") == (w.Repo != ""):
		return codeAt{}, fmt.Errorf("%w：按服务读给 namespace + service，按仓库读给 repo，两种只给一种", toolkit.ErrInvalidParams)
	case w.Service != "":
		if e.locator == nil {
			return codeAt{}, errNotWired("定位到代码")
		}
		t := codelocate.CodeTarget{ClusterID: clusterID, Namespace: w.Namespace, Service: w.Service, Env: envFilter(w.Environment), Revision: w.Revision}
		r, err := e.locator.Resolve(ctx, t)
		if err != nil {
			return codeAt{}, codeReadError(err)
		}
		from := codeAtLive
		if w.Revision != "" {
			from = codeAtGiven
		}
		t.Namespace, t.Service, t.Env = r.Service.Namespace, r.Service.Name, &r.Service.Environment
		seenCodeOf(ctx).Add(r.Repo, r.SHA)
		return codeAt{Repo: r.Repo, SHA: r.SHA, From: from, Target: &t}, nil
	}
	if err := e.check(ctx, w.Repo); err != nil {
		return codeAt{}, err
	}
	ref, from := w.Revision, codeAtGiven
	if ref == "" {
		ref, from = codelocate.DefaultHeadRef, codeAtDefaultBranch
	}
	sha, err := e.host.ResolveCommit(ctx, w.Repo, ref)
	if err != nil {
		return codeAt{}, codeReadError(err)
	}
	seenCodeOf(ctx).Add(w.Repo, sha)
	return codeAt{Repo: w.Repo, SHA: sha, From: from}, nil
}

// codeBudgetKey 一次调查里读代码的上限（toolkit.Run 里共用一份）
type codeBudgetKey struct{}

func codeBudgetOf(ctx context.Context) *codelocate.InvestigationBudget {
	return toolkit.RunShared(ctx, codeBudgetKey{}, func() any { return codelocate.NewInvestigationBudget() }).(*codelocate.InvestigationBudget)
}

// codeTool 读代码的工具的处理函数外面包一层：先记一次调用（这一次调查超了上限就不执行），对代码托管的请求记进这一次调查的上限；
// 请求次数在调用中途用完时按「这一次调查读代码的次数用完了」回答
func codeTool[P any](handler func(ctx context.Context, clusterID string, p P) (string, error)) func(context.Context, string, P) (string, error) {
	return func(ctx context.Context, clusterID string, p P) (string, error) {
		b := codeBudgetOf(ctx)
		if err := b.TakeTool(); err != nil {
			return "", codeBudgetError(err)
		}
		out, err := handler(b.Context(ctx), clusterID, p)
		if err != nil && errors.Is(err, codehost.ErrBudgetExhausted) && b.HostExhausted() {
			return "", codeBudgetError(fmt.Errorf("%w：已向代码托管发了 %d 次请求（一次调查最多 %d 次）", codelocate.ErrCodeBudgetExhausted,
				codelocate.InvestigationGitHubCalls, codelocate.InvestigationGitHubCalls))
		}
		return out, err
	}
}

// codeBudgetError 上限到了：模型看得到为什么、接下来怎么办
func codeBudgetError(err error) error {
	return fmt.Errorf("%w：%v。这一次调查不能再读代码了：按已经读到的写结论，没读到的写进还不确定", toolkit.ErrCodeBudgetExhausted, err)
}

// codeReadError 读代码失败 → 给模型的话（按错误类型，⛔ 不比较文案）
func codeReadError(err error) error {
	var env *codelocate.ServiceEnvError
	if errors.As(err, &env) {
		if errors.Is(err, codelocate.ErrEnvironmentRequired) {
			return fmt.Errorf("%w（%w）：这个服务在几个环境里跑的代码不一样，用 environment 说要看哪一个：%s", toolkit.ErrInvalidParams, codelocate.ErrEnvironmentRequired, environmentsText(env.Environments))
		}
		return fmt.Errorf("%w（%w）：见过这个服务，但不在给的环境里；它有：%s", toolkit.ErrNotFound, codelocate.ErrEnvironmentUnknown, environmentsText(env.Environments))
	}
	switch {
	case errors.Is(err, codelocate.ErrServiceNotFound):
		return fmt.Errorf("%w：这个集群里没见过这个服务，也没有它的登记（按链路里的服务名或 K8s Service 名都没有）", toolkit.ErrNotFound)
	case errors.Is(err, codelocate.ErrFileTooLarge):
		return fmt.Errorf("%w：有这个文件，但太大，没有读", codelocate.ErrFileTooLarge)
	case errors.Is(err, codelocate.ErrCodeNotReadable):
		return fmt.Errorf("这个服务的代码读不了（不知道仓库、仓库不在可读范围、或没连 GitHub）：%w", err)
	case errors.Is(err, codelocate.ErrRevisionUnknown):
		return fmt.Errorf("%w：不知道这个服务线上的提交（滚动发布中几个版本同时在线时给 revision），或给的提交不是它跑过的", toolkit.ErrInvalidParams)
	case errors.Is(err, codelocate.ErrInvalidPath), errors.Is(err, codehost.ErrInvalid):
		return fmt.Errorf("%w：路径或提交号不合格", toolkit.ErrInvalidParams)
	case errors.Is(err, codelocate.ErrCodeNotFound), errors.Is(err, codehost.ErrNotFound):
		return fmt.Errorf("%w：那个提交里没有这个文件或这些行，或仓库里没有这个提交", toolkit.ErrNotFound)
	}
	if rl, ok := codehost.RateLimited(err); ok {
		return fmt.Errorf("GitHub 限流中（%s 之后再试），这一步没读到：%w", rl.RetryAt.UTC().Format("15:04:05Z"), err)
	}
	return fmt.Errorf("读代码失败：%w", err)
}

// environmentsText 这个服务有哪几个环境、各自线上的提交
func environmentsText(envs []codelocate.ServiceEnvironment) string {
	parts := make([]string, 0, len(envs))
	for _, e := range envs {
		name := e.Environment
		if name == "" {
			name = "没报环境的（environment 选不出它：用查到的仓库与提交按 repo 读）"
		}
		if e.Revision != "" {
			name += "（线上 " + e.Revision + "）"
		} else {
			name += "（线上的提交认不出或不止一个）"
		}
		parts = append(parts, name)
	}
	return strings.Join(parts, "、")
}

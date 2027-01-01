package codelocate

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"strings"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/detect/errorgroups"
	"AtlHyper/atlhyper_master/shared/model"
)

// ErrorEvidenceReader 一种错误的样例与第一次出现（errorgroups.Service 满足）
type ErrorEvidenceReader interface {
	CodeEvidence(ctx context.Context, q errorgroups.DetailQuery) (*errorgroups.CodeEvidence, error)
}

// RepoVisibility 仓库是不是私有（aitools.GitHubRepoScope 满足，可见性有缓存）
type RepoVisibility interface {
	Private(ctx context.Context, repo string) (bool, error)
}

// 读代码的错误（网关按 errors.Is 给状态码）
var (
	// ErrCodeNotReadable 这个服务没有能读的代码来源（不知道仓库、仓库读不了、没连 GitHub）
	ErrCodeNotReadable = errors.New("这个服务的代码读不了")
	// ErrRevisionUnknown 不知道线上跑的是哪个提交（滚动发布中、认不出），或给的提交不是这个服务跑过的
	ErrRevisionUnknown = errors.New("不知道这个服务线上的提交，或给的提交不是它跑过的")
	// ErrInvalidPath 路径不合格
	ErrInvalidPath = errors.New("路径不合格")
	// ErrCodeNotFound 线上那个提交里没有这个文件 / 仓库里没有这个提交
	ErrCodeNotFound = errors.New("仓库里没有")
	// ErrFileTooLarge 有这个文件，但太大没有读（⛔ 不当成没有、不当成空文件）
	ErrFileTooLarge = errors.New("file_too_large")
	// ErrCodeHostLimited GitHub 限流中或这一次的调用次数用完了
	ErrCodeHostLimited = errors.New("GitHub 限流中")
)

// 每次请求调 GitHub 的上限（缓存命中不算）
const (
	// errorCodeCallBudget 打开一种错误的代码位置：解析提交 1 + 目录树 1 + 试读 ≤5 + 认生成的代码读文件 ≤8（主位置那一份片段也要读，同一份缓存）
	// + 追溯 ≤3 + 包含关系 ≤8 + 第一次出现之前的两次发布 2 + 这一回之前的两次发布 2 + 搜索 1
	errorCodeCallBudget = 32
	// readCallBudget 片段、一个提交：解析提交 + 读一次
	readCallBudget = 4
	// historyCallBudget 修改历史：解析提交 + 列提交 + 最近 historyReleases 次发布各比较一次
	historyCallBudget = 16
	historyReleases   = 12
	// historyRows 包含关系查找用的版本历史行数
	historyRows = 100
)

// reasonOf 调 GitHub 失败 → 原因码（按错误类型，⛔ 不比较文案）
func reasonOf(err error) string {
	if rl, ok := codehost.RateLimited(err); ok {
		if rl.Resource == codehost.ResourceSearch {
			return model.CodeLocSearchRateLimited
		}
		return model.CodeLocGitHubRateLimited
	}
	if errors.Is(err, codehost.ErrBudgetExhausted) {
		return model.CodeLocCallBudgetExceeded
	}
	return model.CodeLocGitHubFailed
}

// hostErr 读代码的接口：GitHub 的错误 → 网关认得的错误
func hostErr(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, codehost.ErrNotFound):
		return errors.Join(ErrCodeNotFound, err)
	case errors.Is(err, codehost.ErrInvalid):
		return errors.Join(ErrInvalidPath, err)
	case errors.Is(err, codehost.ErrTooLarge):
		return errors.Join(ErrFileTooLarge, err)
	case errors.Is(err, codehost.ErrBudgetExhausted):
		return errors.Join(ErrCodeHostLimited, err)
	}
	if _, ok := codehost.RateLimited(err); ok {
		return errors.Join(ErrCodeHostLimited, err)
	}
	return err
}

// BlobURL 仓库里一个文件在某个提交下的页面（带行时跳到那一行；from < to 时是一段）
func BlobURL(repo, sha, path string, from, to int) string {
	u := url.URL{Scheme: "https", Host: "github.com", Path: "/" + repo + "/blob/" + sha + "/" + strings.TrimPrefix(path, "/")}
	switch {
	case from > 0 && to > from:
		u.Fragment = "L" + itoa(from) + "-L" + itoa(to)
	case from > 0:
		u.Fragment = "L" + itoa(from)
	}
	return u.String()
}

// commitURL 一个提交的页面
func commitURL(repo, sha string) string {
	u := url.URL{Scheme: "https", Host: "github.com", Path: "/" + repo + "/commit/" + sha}
	return u.String()
}

func itoa(n int) string { return strconv.Itoa(n) }

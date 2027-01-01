// Package githubhost codehost.CodeHost 的 GitHub 实现：REST 用 go-github，按行追溯用 GraphQL（githubv4，查询用结构体 + 变量对象，⛔ 不拼字符串）。
// 认证由调用方给的 http.Client 负责（GitHub App 的安装令牌，见 github.Client.InstallationHTTPClient）。
package githubhost

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	gh "github.com/google/go-github/v93/github"
	"github.com/shurcooL/githubv4"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/common/logger"
)

var log = logger.Module("CodeHost")

// 每次调用的超时
const (
	callTimeout = 10 * time.Second
	treeTimeout = 20 * time.Second // 大仓库的递归目录树
)

// Host GitHub 上读代码
type Host struct {
	rest *gh.Client
	gql  *githubv4.Client
	now  func() time.Time
}

var _ codehost.CodeHost = (*Host)(nil)

// Options 测试用：换成假的 REST 与 GraphQL 地址（空 = github.com）
type Options struct {
	RESTBaseURL string // 以 / 结尾
	GraphQLURL  string
}

// NewGitHubCodeHost 创建；httpClient 负责认证
func NewGitHubCodeHost(httpClient *http.Client, opts Options) (*Host, error) {
	base := httpClient.Transport
	if base == nil {
		base = http.DefaultTransport
	}
	restHTTP := &http.Client{Transport: limitTransport{base: base}, Timeout: httpClient.Timeout}
	ghOpts := []gh.ClientOptionsFunc{gh.WithHTTPClient(restHTTP), gh.WithUserAgent("AtlHyper")}
	if opts.RESTBaseURL != "" {
		ghOpts = append(ghOpts, gh.WithURLs(&opts.RESTBaseURL, &opts.RESTBaseURL))
	}
	rest, err := gh.NewClient(ghOpts...)
	if err != nil {
		return nil, fmt.Errorf("创建 GitHub REST 客户端: %w", err)
	}
	h := &Host{rest: rest, now: time.Now}
	gate := &rateGate{base: limitTransport{base: base}, now: func() time.Time { return h.now() }}
	gqlHTTP := &http.Client{Transport: gate, Timeout: httpClient.Timeout}
	if opts.GraphQLURL != "" {
		h.gql = githubv4.NewEnterpriseClient(opts.GraphQLURL, gqlHTTP)
	} else {
		h.gql = githubv4.NewClient(gqlHTTP)
	}
	return h, nil
}

// mapErr go-github 的错误 → codehost 的错误（按类型判断，⛔ 不比较文案）；限流与失败记一条日志（「没有」不记）
func (h *Host) mapErr(op, resource string, err error) error {
	if err == nil {
		return nil
	}
	out := h.classify(op, resource, err)
	switch rl, limited := codehost.RateLimited(out); {
	case limited:
		log.Warn("GitHub 限流中", "resource", rl.Resource, "op", op, "retryAt", rl.RetryAt.UTC().Format(time.RFC3339))
	case errors.Is(out, codehost.ErrNotFound), errors.Is(out, codehost.ErrInvalid), errors.Is(out, codehost.ErrTooLarge), errors.Is(out, context.Canceled):
	default:
		log.Warn("调 GitHub 失败", "resource", resource, "op", op, "err", out)
	}
	return out
}

func (h *Host) classify(op, resource string, err error) error {
	if _, ok := codehost.RateLimited(err); ok {
		return err
	}
	var rl *gh.RateLimitError
	if errors.As(err, &rl) {
		return &codehost.RateLimitedError{Resource: resource, RetryAt: rl.Rate.Reset.Time}
	}
	var abuse *gh.AbuseRateLimitError
	if errors.As(err, &abuse) {
		wait := time.Minute
		if abuse.RetryAfter != nil && *abuse.RetryAfter > 0 {
			wait = *abuse.RetryAfter
		}
		return &codehost.RateLimitedError{Resource: resource, RetryAt: h.now().Add(wait)}
	}
	if errors.Is(err, gh.ErrPathForbidden) {
		return fmt.Errorf("%w: %s", codehost.ErrInvalid, op)
	}
	var er *gh.ErrorResponse
	if errors.As(err, &er) && er.Response != nil {
		if slices.ContainsFunc(er.Errors, func(e gh.Error) bool { return e.Code == "too_large" }) {
			return fmt.Errorf("%w: %s (%d)", codehost.ErrTooLarge, op, er.Response.StatusCode)
		}
		switch er.Response.StatusCode {
		case http.StatusNotFound, http.StatusUnprocessableEntity:
			// 404：没有这个仓库 / 提交 / 文件（或私有仓库读不了）；422：没有这个提交号
			return fmt.Errorf("%w: %s (%d)", codehost.ErrNotFound, op, er.Response.StatusCode)
		}
		return fmt.Errorf("github %s: HTTP %d", op, er.Response.StatusCode)
	}
	if errors.Is(err, errResponseTooLarge) {
		return fmt.Errorf("%w: %s 的响应超过上限", codehost.ErrTooLarge, op)
	}
	return fmt.Errorf("github %s: %w", op, err)
}

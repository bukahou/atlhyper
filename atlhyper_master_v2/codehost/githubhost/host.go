// Package githubhost codehost.CodeHost 的 GitHub 实现：REST 用 go-github，按行追溯用 GraphQL（githubv4，查询用结构体 + 变量对象，⛔ 不拼字符串）。
// 认证由调用方给的 http.Client 负责（GitHub App 的安装令牌，见 github.Client.InstallationHTTPClient）。
package githubhost

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	gh "github.com/google/go-github/v93/github"
	"github.com/shurcooL/githubv4"

	"AtlHyper/atlhyper_master_v2/codehost"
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
	case errors.Is(out, codehost.ErrNotFound), errors.Is(out, codehost.ErrInvalid), errors.Is(out, context.Canceled):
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

func split(repo string) (string, string, error) { return codehost.SplitRepo(repo) }

func (h *Host) ResolveCommit(ctx context.Context, repo, ref string) (string, error) {
	owner, name, err := split(repo)
	if err != nil {
		return "", err
	}
	if ref == "" || strings.ContainsAny(ref, " \t\n:~^\\") {
		return "", fmt.Errorf("%w: 引用不合格: %q", codehost.ErrInvalid, ref)
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	sha, _, err := h.rest.Repositories.GetCommitSHA1(ctx, owner, name, ref, "")
	if err != nil {
		return "", h.mapErr("resolve commit", codehost.ResourceCore, err)
	}
	if !codehost.FullSHA(sha) {
		return "", fmt.Errorf("github resolve commit: 回的不是提交号")
	}
	return sha, nil
}

func (h *Host) Tree(ctx context.Context, repo, sha string) (*codehost.Tree, error) {
	owner, name, err := split(repo)
	if err != nil {
		return nil, err
	}
	if !codehost.FullSHA(sha) {
		return nil, fmt.Errorf("%w: 目录树要完整提交号", codehost.ErrInvalid)
	}
	ctx, cancel := context.WithTimeout(ctx, treeTimeout)
	defer cancel()
	t, _, err := h.rest.Git.GetTree(ctx, owner, name, sha, true)
	if err != nil {
		return nil, h.mapErr("tree", codehost.ResourceCore, err)
	}
	out := &codehost.Tree{SHA: sha, Truncated: t.GetTruncated(), Paths: make([]string, 0, len(t.Entries))}
	for _, e := range t.Entries {
		if e.GetType() == "blob" {
			out.Paths = append(out.Paths, e.GetPath())
		}
	}
	return out, nil
}

func (h *Host) ReadFile(ctx context.Context, repo, path, ref string) (*codehost.File, error) {
	owner, name, err := split(repo)
	if err != nil {
		return nil, err
	}
	clean, err := codehost.CleanPath(path, false)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	fc, dir, _, err := h.rest.Repositories.GetContents(ctx, owner, name, clean, &gh.RepositoryContentGetOptions{Ref: ref})
	if err != nil {
		return nil, h.mapErr("read file", codehost.ResourceCore, err)
	}
	if fc == nil || dir != nil {
		return nil, fmt.Errorf("%w: 不是文件: %s", codehost.ErrNotFound, clean)
	}
	if fc.GetEncoding() == "none" {
		return nil, fmt.Errorf("%w: %s（%d 字节）", codehost.ErrTooLarge, clean, fc.GetSize())
	}
	content, err := fc.GetContent()
	if err != nil {
		return nil, fmt.Errorf("github read file: 解码: %w", err)
	}
	return &codehost.File{Path: clean, Ref: ref, Content: content, Size: fc.GetSize()}, nil
}

func (h *Host) GetCommit(ctx context.Context, repo, sha string) (*codehost.CommitDetail, error) {
	owner, name, err := split(repo)
	if err != nil {
		return nil, err
	}
	if !codehost.ValidSHA(sha) {
		return nil, fmt.Errorf("%w: 提交号不合格: %q", codehost.ErrInvalid, sha)
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	rc, resp, err := h.rest.Repositories.GetCommit(ctx, owner, name, sha, nil)
	if err != nil {
		return nil, h.mapErr("get commit", codehost.ResourceCore, err)
	}
	out := &codehost.CommitDetail{Commit: commitOf(rc), Files: filesOf(rc.Files), FilesClipped: resp != nil && resp.NextPage != 0}
	return out, nil
}

func (h *Host) CompareCommits(ctx context.Context, repo, base, head string) (*codehost.Comparison, error) {
	owner, name, err := split(repo)
	if err != nil {
		return nil, err
	}
	if !codehost.ValidSHA(base) || !codehost.ValidSHA(head) {
		return nil, fmt.Errorf("%w: 提交号不合格: %q...%q", codehost.ErrInvalid, base, head)
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	c, _, err := h.rest.Repositories.CompareCommits(ctx, owner, name, base, head, nil)
	if err != nil {
		return nil, h.mapErr("compare", codehost.ResourceCore, err)
	}
	out := &codehost.Comparison{Status: c.GetStatus(), AheadBy: c.GetAheadBy(), BehindBy: c.GetBehindBy(),
		Commits: make([]codehost.Commit, 0, len(c.Commits)), Truncated: c.GetTotalCommits() > len(c.Commits), Files: filesOf(c.Files)}
	for _, rc := range c.Commits {
		out.Commits = append(out.Commits, commitOf(rc))
	}
	return out, nil
}

func (h *Host) ListCommits(ctx context.Context, repo string, q codehost.CommitQuery) ([]codehost.Commit, error) {
	owner, name, err := split(repo)
	if err != nil {
		return nil, err
	}
	path, err := codehost.CleanPath(q.Path, true)
	if err != nil {
		return nil, err
	}
	limit := q.Limit
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	opts := &gh.CommitsListOptions{SHA: q.Ref, Path: path, ListOptions: gh.ListOptions{PerPage: limit}}
	if !q.Since.IsZero() {
		opts.Since = q.Since.UTC()
	}
	if !q.Until.IsZero() {
		opts.Until = q.Until.UTC()
	}
	rcs, _, err := h.rest.Repositories.ListCommits(ctx, owner, name, opts)
	if err != nil {
		return nil, h.mapErr("list commits", codehost.ResourceCore, err)
	}
	out := make([]codehost.Commit, 0, len(rcs))
	for _, rc := range rcs {
		out = append(out, commitOf(rc))
	}
	return out, nil
}

// maxSearchResults 代码搜索取几个
const maxSearchResults = 10

func (h *Host) SearchCode(ctx context.Context, repo, query string) ([]codehost.CodeSearchResult, error) {
	if _, _, err := split(repo); err != nil {
		return nil, err
	}
	if strings.TrimSpace(query) == "" {
		return nil, fmt.Errorf("%w: 搜索词为空", codehost.ErrInvalid)
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	res, _, err := h.rest.Search.Code(ctx, query+" repo:"+repo, &gh.SearchOptions{ListOptions: gh.ListOptions{PerPage: maxSearchResults}})
	if err != nil {
		return nil, h.mapErr("search code", codehost.ResourceSearch, err)
	}
	out := make([]codehost.CodeSearchResult, 0, len(res.CodeResults))
	for _, r := range res.CodeResults {
		out = append(out, codehost.CodeSearchResult{Path: r.GetPath()})
	}
	return out, nil
}

func (h *Host) IsPrivateRepo(ctx context.Context, repo string) (bool, error) {
	owner, name, err := split(repo)
	if err != nil {
		return false, err
	}
	ctx, cancel := context.WithTimeout(ctx, callTimeout)
	defer cancel()
	r, _, err := h.rest.Repositories.Get(ctx, owner, name)
	if err != nil {
		return false, h.mapErr("get repo", codehost.ResourceCore, err)
	}
	if r.Private == nil {
		return false, fmt.Errorf("github get repo: 仓库信息里没有 private 字段: %s", repo)
	}
	return *r.Private, nil
}

func commitOf(rc *gh.RepositoryCommit) codehost.Commit {
	c := codehost.Commit{SHA: rc.GetSHA(), URL: rc.GetHTMLURL()}
	if rc.Commit != nil {
		c.Message = rc.Commit.GetMessage()
		if a := rc.Commit.Author; a != nil {
			c.Author = a.GetName()
			c.Date = a.GetDate().Time
		}
	}
	if rc.Author != nil {
		c.AvatarURL = rc.Author.GetAvatarURL()
	}
	return c
}

func filesOf(in []*gh.CommitFile) []codehost.CommitFile {
	out := make([]codehost.CommitFile, 0, len(in))
	for _, f := range in {
		out = append(out, codehost.CommitFile{Path: f.GetFilename(), PreviousPath: f.GetPreviousFilename(), Status: f.GetStatus(),
			Additions: f.GetAdditions(), Deletions: f.GetDeletions(), Patch: f.GetPatch()})
	}
	return out
}

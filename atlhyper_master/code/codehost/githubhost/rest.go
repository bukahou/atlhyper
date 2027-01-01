package githubhost

import (
	"context"
	"fmt"
	"strings"

	gh "github.com/google/go-github/v93/github"

	"AtlHyper/atlhyper_master/code/codehost"
)

// REST 的读法（go-github）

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
	if fc.GetSize() > maxFileBytes {
		return nil, fmt.Errorf("%w: %s（%d 字节）", codehost.ErrTooLarge, clean, fc.GetSize())
	}
	if fc.GetEncoding() == "none" { // 超过 1 MB 的 contents 接口不给内容，按 blob 取原文
		raw, err := h.readBlob(ctx, owner, name, fc.GetSHA())
		if err != nil {
			return nil, err
		}
		return &codehost.File{Path: clean, Ref: ref, Content: raw, Size: len(raw)}, nil
	}
	content, err := fc.GetContent()
	if err != nil {
		return nil, fmt.Errorf("github read file: 解码: %w", err)
	}
	return &codehost.File{Path: clean, Ref: ref, Content: content, Size: fc.GetSize()}, nil
}

// readBlob 按 blob 的编号取原文（多发一次请求，记进调用次数）
func (h *Host) readBlob(ctx context.Context, owner, name, blobSHA string) (string, error) {
	if err := codehost.TakeCall(ctx); err != nil {
		return "", err
	}
	raw, _, err := h.rest.Git.GetBlobRaw(ctx, owner, name, blobSHA)
	if err != nil {
		return "", h.mapErr("read blob", codehost.ResourceCore, err)
	}
	return string(raw), nil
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

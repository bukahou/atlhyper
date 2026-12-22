package codelocate

import (
	"context"
	"strings"
	"unicode/utf8"

	"AtlHyper/atlhyper_master_v2/ai/toolbase/scrub"
	"AtlHyper/atlhyper_master_v2/codehost"
	"AtlHyper/atlhyper_master_v2/codelocate/origin"
	"AtlHyper/atlhyper_master_v2/codelocate/redact"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/common/truncate"
)

// 片段、提交、修改历史的上限
const (
	SnippetMaxAround   = 30
	snippetLineRunes   = 500
	commitMessageRunes = 6000
	commitMaxFiles     = 40
	commitPatchRunes   = 4000
	HistoryMaxLimit    = 50
	withheldCredential = "credential_file"
)

// CodeTarget 按服务问代码（后端自己取仓库与线上提交；只能读这个服务的代码来源的仓库，⛔ 不收任意仓库名）
type CodeTarget struct {
	ClusterID, Namespace, Service string
	// Env 哪个环境：nil = 没说（见 oneService），空串 = 没报环境的那一个
	Env *string
	// Revision 可选：必须是这个服务线上或版本历史里出现过的提交；空 = 线上的那个
	Revision string
}

// CodeRead 读到的代码与它是不是私有仓库的（私有仓库的代码每次读都记审计）
type CodeRead[T any] struct {
	Value   T
	Repo    string
	SHA     string
	Private bool
}

// open 认出这个服务的仓库与要读的提交（完整提交号）
func (l *Locator) open(ctx context.Context, t CodeTarget) (serviceCode, string, error) {
	in, err := l.inputs(ctx, t.ClusterID)
	if err != nil {
		return serviceCode{}, "", err
	}
	id, err := l.oneService(in, t.Namespace, t.Service, t.Env)
	if err != nil {
		return serviceCode{}, "", err
	}
	sc := l.codeOf(ctx, in, id)
	if sc.reason != "" {
		return sc, "", ErrCodeNotReadable
	}
	rev := t.Revision
	if rev == "" {
		rev, _ = sc.liveRevision()
	} else if !codehost.ValidSHA(rev) || !revisionAllowed(sc, l.history(ctx, t.ClusterID, sc), rev) {
		return sc, "", ErrRevisionUnknown
	}
	if rev == "" {
		return sc, "", ErrRevisionUnknown
	}
	full, err := l.resolve(ctx, sc.repo, rev)
	if err != nil {
		return sc, "", hostErr(err)
	}
	return sc, full, nil
}

// Snippet 一个文件在线上那个提交下第 line 行前后 before / after 行（各最多 SnippetMaxAround）；凭据类文件不给内容，Secret 清单与疑似凭据替换掉
func (l *Locator) Snippet(ctx context.Context, t CodeTarget, path string, line, before, after int) (*CodeRead[model.CodeSnippet], error) {
	clean, err := codehost.CleanPath(path, false)
	if err != nil || line < 1 {
		return nil, ErrInvalidPath
	}
	ctx = codehost.WithCallBudget(ctx, readCallBudget)
	sc, sha, err := l.open(ctx, t)
	if err != nil {
		return nil, err
	}
	before, after = clamp(before, 0, SnippetMaxAround), clamp(after, 0, SnippetMaxAround)
	out := model.CodeSnippet{Repo: sc.repo, Revision: sha, Path: clean, Highlight: line, Lines: []string{}}
	res := &CodeRead[model.CodeSnippet]{Repo: sc.repo, SHA: sha, Private: sc.private}
	if redact.IsCredentialFile(clean) {
		out.Withheld, out.StartLine, out.URL = withheldCredential, line, BlobURL(sc.repo, sha, clean, line, 0)
		res.Value = out
		return res, nil
	}
	f, err := l.d.Code.ReadFile(ctx, sc.repo, clean, sha)
	if err != nil {
		return nil, hostErr(err)
	}
	all, redacted := sourceLines(f.Content)
	out.TotalLines = len(all)
	if line > len(all) {
		return nil, ErrCodeNotFound
	}
	from, to := max(1, line-before), min(len(all), line+after)
	out.StartLine = from
	out.Redacted = redacted
	for _, text := range all[from-1 : to] {
		if utf8.RuneCountInString(text) > snippetLineRunes {
			text = truncate.Runes(text, snippetLineRunes, "…")
		}
		out.Lines = append(out.Lines, text)
	}
	out.URL = BlobURL(sc.repo, sha, clean, from, to)
	res.Value = out
	return res, nil
}

// CommitDetail 这个服务的仓库里一个提交改了什么（说明最多 6000 字符、最多 40 个文件、每个文件的改动最多 4000 字符；凭据类文件不给改动）
func (l *Locator) CommitDetail(ctx context.Context, t CodeTarget, sha string) (*CodeRead[model.CodeCommitDetail], error) {
	if !codehost.ValidSHA(sha) {
		return nil, ErrInvalidPath
	}
	ctx = codehost.WithCallBudget(ctx, readCallBudget)
	t.Revision = "" // 提交在这个服务的仓库里就行（仓库是允许名单）；不必是跑过的
	in, err := l.inputs(ctx, t.ClusterID)
	if err != nil {
		return nil, err
	}
	id, err := l.oneService(in, t.Namespace, t.Service, t.Env)
	if err != nil {
		return nil, err
	}
	sc := l.codeOf(ctx, in, id)
	if sc.reason != "" {
		return nil, ErrCodeNotReadable
	}
	c, err := l.d.Code.GetCommit(ctx, sc.repo, sha)
	if err != nil {
		return nil, hostErr(err)
	}
	out := model.CodeCommitDetail{Repo: sc.repo, SHA: c.SHA, Short: shortSHA(c.SHA), Title: c.Title(), Author: c.Author, At: database.Stamp(c.Date),
		URL: commitURL(sc.repo, c.SHA), Files: []model.CodeCommitFile{}}
	msg, _ := scrub.Text(c.Message)
	if utf8.RuneCountInString(msg) > commitMessageRunes {
		msg, out.MessageClipped = truncate.Runes(msg, commitMessageRunes, "…"), true
	}
	out.Message = msg
	if !c.FilesClipped {
		n := len(c.Files)
		out.FilesTotal = &n
	}
	for i, f := range c.Files {
		if i == commitMaxFiles {
			break
		}
		cf := model.CodeCommitFile{Path: f.Path, PreviousPath: f.PreviousPath, Status: f.Status, Additions: f.Additions, Deletions: f.Deletions}
		p := CleanPatch(f.Path, f.Patch, commitPatchRunes)
		cf.Patch, cf.Withheld, cf.Redacted, cf.PatchClipped = p.Patch, p.Withheld, p.Redacted, p.Clipped
		out.Files = append(out.Files, cf)
	}
	out.FilesShown = len(out.Files)
	return &CodeRead[model.CodeCommitDetail]{Value: out, Repo: sc.repo, SHA: c.SHA, Private: sc.private}, nil
}

// Patch 一个文件的改动交出去之前的样子
type Patch struct {
	Patch    string
	Withheld string // credential_file：凭据类文件不给改动
	Redacted bool   // Secret 清单的值或疑似凭据换掉了
	Clipped  bool   // 超过上限截了
}

// CleanPatch 一个文件的改动交出去之前：凭据类文件不给；Secret 清单的值与疑似凭据替换掉；超过 maxRunes 截断（页面与 AI 读提交共用）
func CleanPatch(path, patch string, maxRunes int) Patch {
	if redact.IsCredentialFile(path) {
		return Patch{Withheld: withheldCredential}
	}
	cleaned := redact.SecretManifestsInPatch(patch)
	scrubbed, counts := scrub.Text(cleaned)
	out := Patch{Redacted: cleaned != patch || scrub.Total(counts) > 0}
	if utf8.RuneCountInString(scrubbed) > maxRunes {
		scrubbed, out.Clipped = truncate.Runes(scrubbed, maxRunes, "…"), true
	}
	out.Patch = scrubbed
	return out
}

// PathHistory 以线上提交为起点、改了 path（文件或目录；空 = 整个仓库）的提交，每条带随哪次发布上线
// （版本历史里相邻两次发布之间的提交；早于有记录的最早一次发布的写 before_history）
func (l *Locator) PathHistory(ctx context.Context, t CodeTarget, path string, limit int) (*CodeRead[model.CodePathHistory], error) {
	clean, err := codehost.CleanPath(path, true)
	if err != nil {
		return nil, ErrInvalidPath
	}
	limit = clamp(limit, 1, HistoryMaxLimit)
	ctx = codehost.WithCallBudget(ctx, historyCallBudget)
	sc, sha, err := l.open(ctx, t)
	if err != nil {
		return nil, err
	}
	commits, err := l.d.Code.ListCommits(ctx, sc.repo, codehost.CommitQuery{Ref: sha, Path: clean, Limit: limit})
	if err != nil {
		return nil, hostErr(err)
	}
	releases := l.releaseCommits(ctx, sc, l.history(ctx, t.ClusterID, sc), sha)
	out := model.CodePathHistory{Repo: sc.repo, Revision: sha, Path: clean, Items: make([]model.CodePathCommit, 0, len(commits))}
	for _, c := range commits {
		it := model.CodePathCommit{SHA: c.SHA, Short: shortSHA(c.SHA), Title: c.Title(), Author: c.Author, At: database.Stamp(c.Date), URL: commitURL(sc.repo, c.SHA),
			LiveBasis: releases.basisOf(c.SHA)}
		if r, ok := releases.by[c.SHA]; ok {
			it.LiveAt, it.LiveRevision = database.Stamp(r.FirstSeen), shortSHA(r.Revision)
		}
		out.Items = append(out.Items, it)
	}
	return &CodeRead[model.CodePathHistory]{Value: out, Repo: sc.repo, SHA: sha, Private: sc.private}, nil
}

// releaseIndex 提交 → 带它上线的那次发布
type releaseIndex struct {
	by       map[string]origin.Revision
	complete bool // 最近的发布都比较成功了，且线上就是最后那次（没对上的才敢说早于记录）
	known    bool // 有版本历史
}

// liveUnknown 说不清随哪次发布上线
const liveUnknown = "unknown"

func (r releaseIndex) basisOf(sha string) string {
	switch {
	case !r.known:
		return liveUnknown
	case r.by[sha].Revision != "":
		return origin.LiveHistory
	case r.complete:
		return origin.LiveBeforeHistory
	}
	return liveUnknown
}

// releaseCommits 最近 historyReleases 次发布各带进来哪些提交（比较相邻两次发布）；live 是列提交的起点（线上的完整提交号）
func (l *Locator) releaseCommits(ctx context.Context, sc serviceCode, hist []origin.Revision, live string) releaseIndex {
	idx := releaseIndex{by: map[string]origin.Revision{}, known: len(hist) > 0, complete: true}
	revs := dedupeRevisions(hist)
	start := max(1, len(revs)-historyReleases)
	if start > 1 || len(revs) == 0 || !strings.HasPrefix(live, revs[len(revs)-1].Revision) {
		idx.complete = false // 更早的发布没比较、或线上比记录新：没对上的说不清
	}
	for i := start; i < len(revs); i++ {
		cmp, err := l.d.Code.CompareCommits(ctx, sc.repo, revs[i-1].Revision, revs[i].Revision)
		if err != nil || cmp.Truncated {
			idx.complete = false
			continue
		}
		for _, c := range cmp.Commits {
			idx.by[c.SHA] = revs[i]
		}
	}
	return idx
}

// dedupeRevisions 去掉连续相同的提交（同一个提交换了镜像摘要不算一次发布）
func dedupeRevisions(in []origin.Revision) []origin.Revision {
	out := make([]origin.Revision, 0, len(in))
	for _, r := range in {
		if len(out) > 0 && out[len(out)-1].Revision == r.Revision {
			continue
		}
		out = append(out, r)
	}
	return out
}

func clamp(v, lo, hi int) int { return max(lo, min(hi, v)) }

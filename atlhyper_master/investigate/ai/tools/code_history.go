package tools

import (
	"context"
	"fmt"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master/code/codehost"
	"AtlHyper/atlhyper_master/code/codelocate"
	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
)

// 两个版本之间最多列几个提交、几个文件
const (
	maxCompareCommits = 50
	maxCompareFiles   = 100
)

type codeHistoryParams struct {
	codeWhere
	Path      string `json:"path" jsonschema:"文件或目录路径，相对于仓库根目录"`
	StartLine int    `json:"startLine,omitempty" jsonschema:"按行追溯从第几行起（与 endLine 一起给；不给只列这个路径最近的提交）"`
	EndLine   int    `json:"endLine,omitempty" jsonschema:"按行追溯到第几行（含）"`
}

type codeCompareParams struct {
	Repo string `json:"repo" jsonschema:"仓库全名 owner/repo"`
	Base string `json:"base" jsonschema:"旧的那个版本（提交号 7–40 位）"`
	Head string `json:"head" jsonschema:"新的那个版本（提交号 7–40 位）"`
}

// blameLine 按行追溯的一段
type blameLine struct {
	Lines  string    `json:"lines"`
	SHA    string    `json:"sha"`
	Date   time.Time `json:"date"`
	Author string    `json:"author"`
	Title  string    `json:"title"`
}

// pathCommit 改过这个路径的一个提交；按服务读时带它随哪次发布上线
type pathCommit struct {
	SHA      string    `json:"sha"`
	Date     time.Time `json:"date"`
	Author   string    `json:"author"`
	Title    string    `json:"title"`
	LiveFrom string    `json:"liveFrom,omitempty"` // history = 随某次发布上线（liveAt / liveRevision）；before_history = 早于有记录的发布；unknown = 不知道
	LiveAt   string    `json:"liveAt,omitempty"`
	LiveRev  string    `json:"liveRevision,omitempty"`
}

func codeHistoryTool(e codeEnv) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[codeHistoryParams]{
		Name: CodeHistoryToolName,
		Description: fmt.Sprintf("看一段代码的修改历史：给 startLine / endLine 时按行追溯这几行各是哪个提交最后改的（一次最多 %d 行），"+
			"另列这个路径从读的那个提交往回最近的 %d 个提交；按服务读时每个提交带它随哪次发布上线（按 AtlHyper 记下的版本历史）。"+
			"新引入还是旧问题以后端给的判断为准，这个工具用来看是谁、为什么改了这几行。",
			codelocate.BlameMaxLines, codelocate.RecentPathMax),
		Mentions:    []toolkit.Mention{codeSourceHint, readCommitHint},
		Permission:  toolkit.PermCodeRead,
		Sensitivity: toolkit.S1Content, // 提交说明与作者名
		Label:       toolkit.LabelCode,
		Refine: func(s *jsonschema.Schema) {
			codeWhereProps(s)
			s.Properties["startLine"].Minimum = ptr(1.0)
			s.Properties["endLine"].Minimum = ptr(1.0)
		},
		Handler: codeTool(func(ctx context.Context, clusterID string, p codeHistoryParams) (string, error) {
			if (p.StartLine > 0) != (p.EndLine > 0) || p.StartLine > p.EndLine {
				return "", fmt.Errorf("%w：按行追溯要同时给 startLine 与 endLine，且 startLine 不大于 endLine", toolkit.ErrInvalidParams)
			}
			at, err := e.where(ctx, clusterID, p.codeWhere)
			if err != nil {
				return "", err
			}
			clean, err := codehost.CleanPath(p.Path, true)
			if err != nil {
				return "", fmt.Errorf("%w：路径不合格", toolkit.ErrInvalidParams)
			}
			out := map[string]any{"repo": at.Repo, "revision": codehost.ShortSHA(at.SHA), "from": at.From, "path": clean}
			at.noteEnvironment(out)
			if p.StartLine > 0 {
				segs, err := codelocate.RepoBlame(ctx, e.host, at.Repo, at.SHA, clean, p.StartLine, p.EndLine)
				if err != nil {
					return "", codeReadError(err)
				}
				lines := make([]blameLine, 0, len(segs))
				for _, s := range segs {
					lines = append(lines, blameLine{Lines: fmt.Sprintf("%d-%d", s.From, s.To), SHA: codehost.ShortSHA(s.SHA), Date: s.At, Author: s.Author, Title: s.Title})
				}
				out["blame"] = lines
			}
			commits, err := e.pathCommits(ctx, at, clean)
			if err != nil {
				return "", codeReadError(err)
			}
			out["commits"] = commits
			return marshal(out)
		}),
	})
}

// pathCommits 改过这个路径的最近几个提交：按服务读时经定位到代码取（带随哪次发布上线），按仓库读时直接列
func (e codeEnv) pathCommits(ctx context.Context, at codeAt, clean string) ([]pathCommit, error) {
	if at.Target != nil {
		t := *at.Target
		t.Revision = at.SHA
		h, err := e.locator.PathHistory(ctx, t, clean, codelocate.RecentPathMax)
		if err != nil {
			return nil, err
		}
		out := make([]pathCommit, 0, len(h.Value.Items))
		for _, c := range h.Value.Items {
			out = append(out, pathCommit{SHA: c.Short, Author: c.Author, Title: c.Title, Date: parseStamp(c.At), LiveFrom: c.LiveBasis, LiveAt: c.LiveAt, LiveRev: c.LiveRevision})
		}
		return out, nil
	}
	cs, err := e.host.ListCommits(ctx, at.Repo, codehost.CommitQuery{Ref: at.SHA, Path: clean, Limit: codelocate.RecentPathMax})
	if err != nil {
		return nil, err
	}
	out := make([]pathCommit, 0, len(cs))
	for _, c := range cs {
		title, _ := c.ShortTitle()
		out = append(out, pathCommit{SHA: codehost.ShortSHA(c.SHA), Date: c.Date, Author: c.Author, Title: title})
	}
	return out, nil
}

func parseStamp(s string) time.Time {
	t, _ := time.Parse(time.RFC3339, s)
	return t
}

func codeCompareTool(e codeEnv) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[codeCompareParams]{
		Name: codeCompareToolName,
		Description: fmt.Sprintf("比较同一个仓库的两个版本：head 相对 base 是之后、相同、之前还是分叉，base 之后到 head 为止的提交（最多 %d 个）"+
			"与改了的文件（最多 %d 个，只有路径与增删行，不带改动内容）。看两次发布之间带进了什么时用。", maxCompareCommits, maxCompareFiles),
		Mentions:    []toolkit.Mention{codeSourceHint, readCommitHint},
		Permission:  toolkit.PermCodeRead,
		Sensitivity: toolkit.S1Content,
		Label:       toolkit.LabelCode,
		Refine: func(s *jsonschema.Schema) {
			s.Properties["base"].Pattern = shaParamPattern
			s.Properties["head"].Pattern = shaParamPattern
		},
		Handler: codeTool(func(ctx context.Context, _ string, p codeCompareParams) (string, error) {
			if err := e.check(ctx, p.Repo); err != nil {
				return "", err
			}
			c, err := e.host.CompareCommits(ctx, p.Repo, p.Base, p.Head)
			if err != nil {
				return "", codeReadError(err)
			}
			commits := make([]commitLine, 0, min(len(c.Commits), maxCompareCommits))
			for i := len(c.Commits) - 1; i >= 0 && len(commits) < maxCompareCommits; i-- { // 新的在前
				commits = append(commits, commitLineOf(c.Commits[i]))
			}
			files := make([]map[string]any, 0, min(len(c.Files), maxCompareFiles))
			for _, f := range c.Files {
				if len(files) == maxCompareFiles {
					break
				}
				files = append(files, map[string]any{"path": f.Path, "status": f.Status, "additions": f.Additions, "deletions": f.Deletions})
			}
			out := map[string]any{"repo": p.Repo, "base": p.Base, "head": p.Head, "status": c.Status, "aheadBy": c.AheadBy, "behindBy": c.BehindBy,
				"commits": commits, "files": files}
			if len(c.Commits) > maxCompareCommits || c.Truncated {
				out["commitsClipped"] = true
			}
			if len(c.Files) > maxCompareFiles {
				out["filesClipped"] = true
			}
			return marshal(out)
		}),
	})
}

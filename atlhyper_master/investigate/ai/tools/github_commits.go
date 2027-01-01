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

const (
	maxRecentCommits = 30
	// maxCommitMessageRunes 读一个提交时说明一段给多少个字符（小上下文窗口的模型一次也放得下）
	maxCommitMessageRunes = 6000
	ReadCommitToolName    = "github_read_commit"
	// shaParamPattern 提交号：7–40 位十六进制（与 GitHub 客户端认的一致）
	shaParamPattern = `^[0-9a-f]{7,40}$`
)

// 看一个提交的完整说明（清单上有 github_read_commit 才点名）：列提交的说明里一处、结果里一处
var (
	readCommitHint     = toolkit.Mention{Tools: []string{ReadCommitToolName}, Text: "要看某一条的完整说明用 %s。"}
	readCommitNoteHint = toolkit.Mention{Tools: []string{ReadCommitToolName}, Text: "；要看某一条的完整说明，用 %s 带上它的 sha"}
)

type githubCommitsParams struct {
	Repo     string `json:"repo" jsonschema:"仓库全名 owner/repo"`
	Revision string `json:"revision,omitempty" jsonschema:"从哪个提交往回列（7–40 位；不给从默认分支的最新提交）"`
	Path     string `json:"path,omitempty" jsonschema:"只列改了这个文件或目录的提交"`
	Since    string `json:"since,omitempty" jsonschema:"只列这个时刻之后的（RFC 3339，带偏移）"`
	Until    string `json:"until,omitempty" jsonschema:"只列这个时刻之前的（RFC 3339，带偏移）"`
	Limit    int    `json:"limit,omitempty" jsonschema:"最多几条（不填为 10）"`
}

type githubReadCommitParams struct {
	Repo   string `json:"repo" jsonschema:"仓库全名 owner/repo"`
	SHA    string `json:"sha" jsonschema:"提交号（7–40 位）"`
	Offset int    `json:"offset,omitempty" jsonschema:"从说明的第几个字符起（0 起；上一段给的 nextOffset）；接着读说明时文件与改动不再重复给"`
}

// commitLine 列提交时的一条：提交号、时间、作者在前（结果被截断时先丢后面的），说明只给标题行
type commitLine struct {
	SHA          string    `json:"sha"`
	Date         time.Time `json:"date"`
	Author       string    `json:"author"`
	Title        string    `json:"title"`
	TitleClipped bool      `json:"titleClipped,omitempty"` // 标题行超过 codehost.MaxCommitTitleRunes，已截短
	// FullMessageChars 说明不止标题行时全文多少个字符（全文用 github_read_commit 看）；只有一行时不给
	FullMessageChars int `json:"fullMessageChars,omitempty"`
}

type commitList struct {
	Repo    string       `json:"repo"`
	From    string       `json:"from"` // 从哪个提交往回列（前 7 位）；从默认分支列时为 default_branch
	Path    string       `json:"path,omitempty"`
	Count   int          `json:"count"`
	Note    string       `json:"note,omitempty"`
	Commits []commitLine `json:"commits"`
}

// commitPage 读一个提交：头部（含全文长度与下一段从哪开始）在说明之前，结果被截断时头部还在
type commitPage struct {
	Repo       string    `json:"repo"`
	SHA        string    `json:"sha"`
	Date       time.Time `json:"date"`
	Author     string    `json:"author"`
	URL        string    `json:"url,omitempty"`
	TotalChars int       `json:"totalChars"`
	From       int       `json:"from"`
	NextOffset int       `json:"nextOffset,omitempty"` // 后面还有时下一段的 offset；读完了不给
	Message    string    `json:"message"`
	// Files 改了哪些文件（只在 offset 为 0 的那一段给）；凭据类文件不给改动，Secret 清单的值与疑似凭据已替换
	Files        []commitFile `json:"files,omitempty"`
	FilesClipped bool         `json:"filesClipped,omitempty"` // 文件太多只给了前面的
	PatchClipped bool         `json:"patchClipped,omitempty"` // 改动合计超过上限，后面的文件只给路径与增删行
}

// commitFile 一个提交改了的一个文件
type commitFile struct {
	Path      string `json:"path"`
	Status    string `json:"status"`
	Additions int    `json:"additions"`
	Deletions int    `json:"deletions"`
	Patch     string `json:"patch,omitempty"`
	// Withheld 没给改动的原因：credential_file = 凭据类文件；over_total = 改动合计超过上限
	Withheld string `json:"withheld,omitempty"`
}

// 读一个提交时给的改动：每个文件、合计、文件数的上限
const (
	maxCommitPatchRunes = 2000
	maxCommitPatchTotal = 12000
	maxCommitFiles      = 40
)

// commitLineOf 列提交时的一条
func commitLineOf(c codehost.Commit) commitLine {
	title, clipped := c.ShortTitle()
	line := commitLine{SHA: shortSHA(c.SHA), Date: c.Date, Author: c.Author, Title: title, TitleClipped: clipped}
	if c.Title() != c.Message {
		line.FullMessageChars = len([]rune(c.Message))
	}
	return line
}

func recentCommitsTool(e codeEnv) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[githubCommitsParams]{
		Name: recentCommitsToolName,
		Description: fmt.Sprintf("列仓库的提交：从给的提交（不给为默认分支的最新提交）往回，可只列改了某个文件或目录的、某段时间里的；"+
			"每条给提交号、时间、作者与说明的第一行，最多 %d 条。了解一段时间里的代码变更时用。", maxRecentCommits),
		Mentions:    []toolkit.Mention{codeSourceHint, readCommitHint},
		Permission:  toolkit.PermCodeRead,
		Sensitivity: toolkit.S1Content, // 提交说明与作者名
		Label:       toolkit.LabelCode,
		Refine: func(s *jsonschema.Schema) {
			s.Properties["revision"].Pattern = shaParamPattern
			s.Properties["limit"].Minimum = ptr(1.0)
			s.Properties["limit"].Maximum = ptr(float64(maxRecentCommits))
		},
		Handler: codeTool(func(ctx context.Context, _ string, p githubCommitsParams) (string, error) {
			if err := e.check(ctx, p.Repo); err != nil {
				return "", err
			}
			q := codehost.CommitQuery{Ref: p.Revision, Limit: min(orDefault(p.Limit, 10), maxRecentCommits)}
			var err error
			if q.Path, err = optionalPath(p.Path); err != nil {
				return "", err
			}
			if q.Since, err = optionalTime("since", p.Since); err != nil {
				return "", err
			}
			if q.Until, err = optionalTime("until", p.Until); err != nil {
				return "", err
			}
			commits, err := e.host.ListCommits(ctx, p.Repo, q)
			if err != nil {
				return "", codeReadError(err)
			}
			from := codeAtDefaultBranch
			if p.Revision != "" {
				from = shortSHA(p.Revision)
			}
			out := commitList{Repo: p.Repo, From: from, Path: q.Path, Count: len(commits), Commits: make([]commitLine, 0, len(commits))}
			for _, c := range commits {
				line := commitLineOf(c)
				if line.FullMessageChars > 0 {
					out.Note = "说明只给了第一行" + toolkit.MentionIn(ctx, readCommitNoteHint)
				}
				out.Commits = append(out.Commits, line)
			}
			return marshal(out)
		}),
	})
}

// optionalPath 可选的仓库内路径（文件或目录）；给了就要合格
func optionalPath(p string) (string, error) {
	if p == "" {
		return "", nil
	}
	clean, err := codehost.CleanPath(p, true)
	if err != nil {
		return "", fmt.Errorf("%w：路径不合格", toolkit.ErrInvalidParams)
	}
	return clean, nil
}

// optionalTime 可选的 RFC 3339 时刻；给了就要认得出（⛔ 认不出时不当成没给）
func optionalTime(name, v string) (time.Time, error) {
	if v == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.RFC3339, v)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w：%s 要写成 RFC 3339 时刻（带偏移）", toolkit.ErrInvalidParams, name)
	}
	return t, nil
}

func readCommitTool(e codeEnv) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[githubReadCommitParams]{
		Name: ReadCommitToolName,
		Description: fmt.Sprintf("读一个提交：完整说明（一次给 %d 个字符；没给完时结果里有 nextOffset，带上它接着读）、改了哪些文件（最多 %d 个，路径与增删行）"+
			"与每个文件的改动（每个最多 %d 个字符、合计最多 %d 个字符；凭据类文件不给改动，Secret 清单的值与疑似凭据替换掉）。"+
			"看改出错那几行的提交到底改了什么时用。",
			maxCommitMessageRunes, maxCommitFiles, maxCommitPatchRunes, maxCommitPatchTotal),
		Mentions:    []toolkit.Mention{{Tools: []string{recentCommitsToolName, CodeHistoryToolName}, Text: "提交号用 %s 给的即可。"}},
		Permission:  toolkit.PermCodeRead,
		Sensitivity: toolkit.S1Content, // 提交说明、作者名与改动的代码
		Label:       toolkit.LabelCode,
		Refine: func(s *jsonschema.Schema) {
			s.Properties["sha"].Pattern = shaParamPattern
			s.Properties["offset"].Minimum = ptr(0.0)
		},
		Handler: codeTool(func(ctx context.Context, _ string, p githubReadCommitParams) (string, error) {
			if err := e.check(ctx, p.Repo); err != nil {
				return "", err
			}
			c, err := e.host.GetCommit(ctx, p.Repo, p.SHA)
			if err != nil {
				return "", codeReadError(err)
			}
			seenCodeOf(ctx).Add(p.Repo, c.SHA)
			msg := []rune(c.Message)
			if p.Offset > len(msg) {
				return "", fmt.Errorf("%w：offset %d 超过说明全文的长度（%d 个字符）", toolkit.ErrInvalidParams, p.Offset, len(msg))
			}
			end := min(p.Offset+maxCommitMessageRunes, len(msg))
			page := commitPage{Repo: p.Repo, SHA: c.SHA, Date: c.Date, Author: c.Author, URL: c.URL,
				TotalChars: len(msg), From: p.Offset, Message: string(msg[p.Offset:end])}
			if end < len(msg) {
				page.NextOffset = end
			}
			if p.Offset == 0 {
				page.Files, page.FilesClipped, page.PatchClipped = commitFiles(c)
			}
			return marshal(page)
		}),
	})
}

// commitFiles 一个提交改了的文件与改动（过凭据类文件拦截与脱敏，与页面「这个提交改了什么」同一条规则）；合计超过上限后只给路径与增删行
func commitFiles(c *codehost.CommitDetail) (files []commitFile, filesClipped, patchClipped bool) {
	total := 0
	for i, f := range c.Files {
		if i == maxCommitFiles {
			filesClipped = true
			break
		}
		cf := commitFile{Path: f.Path, Status: f.Status, Additions: f.Additions, Deletions: f.Deletions}
		cp := codelocate.CleanPatch(f.Path, f.Patch, maxCommitPatchRunes)
		switch {
		case cp.Withheld != "":
			cf.Withheld = cp.Withheld
		case total+len([]rune(cp.Patch)) > maxCommitPatchTotal:
			cf.Withheld, patchClipped = withheldOverTotal, true
		default:
			cf.Patch = cp.Patch
			total += len([]rune(cp.Patch))
		}
		files = append(files, cf)
	}
	return files, filesClipped || c.FilesClipped, patchClipped
}

// withheldOverTotal 改动合计超过上限，这个文件只给路径与增删行
const withheldOverTotal = "over_total"

// shortSHA 列提交时给提交号前 7 位（与 github_read_commit 接受的长度一致）
func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

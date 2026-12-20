package tools

import (
	"context"
	"fmt"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/codehost"
)

const (
	maxRecentCommits = 30
	// maxCommitMessageRunes 读一个提交时说明一段给多少个字符（小上下文窗口的模型一次也放得下）
	maxCommitMessageRunes = 6000
	readCommitToolName    = "github_read_commit"
	// shaParamPattern 提交号：7–40 位十六进制（与 GitHub 客户端认的一致）
	shaParamPattern = `^[0-9a-f]{7,40}$`
)

// 看一个提交的完整说明（清单上有 github_read_commit 才点名）：列提交的说明里一处、结果里一处
var (
	readCommitHint     = toolkit.Mention{Tools: []string{readCommitToolName}, Text: "要看某一条的完整说明用 %s。"}
	readCommitNoteHint = toolkit.Mention{Tools: []string{readCommitToolName}, Text: "；要看某一条的完整说明，用 %s 带上它的 sha"}
)

type githubCommitsParams struct {
	Repo  string `json:"repo" jsonschema:"仓库全名 owner/repo"`
	Limit int    `json:"limit,omitempty" jsonschema:"返回最近 N 条（不填为 10）"`
}

type githubReadCommitParams struct {
	Repo   string `json:"repo" jsonschema:"仓库全名 owner/repo"`
	SHA    string `json:"sha" jsonschema:"提交号（7–40 位）"`
	Offset int    `json:"offset,omitempty" jsonschema:"从说明的第几个字符起（0 起；上一段给的 nextOffset）"`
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
	Branch  string       `json:"branch"`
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
}

// commitLineOf 列提交时的一条
func commitLineOf(c codehost.Commit) commitLine {
	title, clipped := c.ShortTitle()
	line := commitLine{SHA: shortSHA(c.SHA), Date: c.Date, Author: c.Author, Title: title, TitleClipped: clipped}
	if c.Title() != c.Message {
		line.FullMessageChars = len([]rune(c.Message))
	}
	return line
}

func recentCommitsTool(client codehost.CodeHost, check func(context.Context, string) error) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[githubCommitsParams]{
		Name: "github_recent_commits",
		Description: fmt.Sprintf("查看仓库 %s 分支最近的提交：每条给提交号、时间、作者与说明的第一行。了解最近的代码变更时用。",
			defaultGitHubBranch),
		Mentions:    []toolkit.Mention{reposForServiceHint, readCommitHint},
		Permission:  toolkit.PermCodeRead,
		Sensitivity: toolkit.S1Content, // 提交说明与作者名
		Label:       toolkit.LabelCode,
		Refine: func(s *jsonschema.Schema) {
			s.Properties["limit"].Minimum = ptr(1.0)
			s.Properties["limit"].Maximum = ptr(float64(maxRecentCommits))
		},
		Handler: func(ctx context.Context, _ string, p githubCommitsParams) (string, error) {
			if err := check(ctx, p.Repo); err != nil {
				return "", err
			}
			commits, err := client.ListCommits(ctx, p.Repo, codehost.CommitQuery{Ref: defaultGitHubBranch, Limit: orDefault(p.Limit, 10)})
			if err != nil {
				return "", fmt.Errorf("获取提交记录失败: %w", err)
			}
			if len(commits) == 0 {
				return fmt.Sprintf("仓库 '%s' 没有提交记录", p.Repo), nil
			}
			out := commitList{Repo: p.Repo, Branch: defaultGitHubBranch, Count: len(commits), Commits: make([]commitLine, 0, len(commits))}
			for _, c := range commits {
				line := commitLineOf(c)
				if line.FullMessageChars > 0 {
					out.Note = "说明只给了第一行" + toolkit.MentionIn(ctx, readCommitNoteHint)
				}
				out.Commits = append(out.Commits, line)
			}
			return marshal(out)
		},
	})
}

func readCommitTool(client codehost.CodeHost, check func(context.Context, string) error) *toolkit.Tool {
	return toolkit.MustDefine(toolkit.Spec[githubReadCommitParams]{
		Name: readCommitToolName,
		Description: fmt.Sprintf("读关联 GitHub 仓库里一个提交的完整说明（一次给 %d 个字符；没给完时结果里有 nextOffset，带上它接着读）。提交说明很长（如一次发布合并了很多改动）、要看细节时用。",
			maxCommitMessageRunes),
		Mentions:    []toolkit.Mention{{Tools: []string{"github_recent_commits"}, Text: "提交号用 %s 给的即可。"}},
		Permission:  toolkit.PermCodeRead,
		Sensitivity: toolkit.S1Content, // 提交说明与作者名（与列提交同一档）
		Label:       toolkit.LabelCode,
		Refine: func(s *jsonschema.Schema) {
			s.Properties["sha"].Pattern = shaParamPattern
			s.Properties["offset"].Minimum = ptr(0.0)
		},
		Handler: func(ctx context.Context, _ string, p githubReadCommitParams) (string, error) {
			if err := check(ctx, p.Repo); err != nil {
				return "", err
			}
			c, err := client.GetCommit(ctx, p.Repo, p.SHA)
			if err != nil {
				return "", fmt.Errorf("读取提交失败: %w", err)
			}
			msg := []rune(c.Message)
			if p.Offset > len(msg) {
				return "", fmt.Errorf("offset %d 超过说明全文的长度（%d 个字符）", p.Offset, len(msg))
			}
			end := min(p.Offset+maxCommitMessageRunes, len(msg))
			page := commitPage{Repo: p.Repo, SHA: c.SHA, Date: c.Date, Author: c.Author, URL: c.URL,
				TotalChars: len(msg), From: p.Offset, Message: string(msg[p.Offset:end])}
			if end < len(msg) {
				page.NextOffset = end
			}
			return marshal(page)
		},
	})
}

// shortSHA 列提交时给提交号前 7 位（与 github_read_commit 接受的长度一致）
func shortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

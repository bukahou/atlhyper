package codehost

import (
	"strings"
	"time"
	"unicode/utf8"

	"AtlHyper/common/truncate"
)

// Commit 一个提交
type Commit struct {
	SHA       string    `json:"sha"`
	Message   string    `json:"message"`
	Author    string    `json:"author"`
	AvatarURL string    `json:"avatarUrl"`
	Date      time.Time `json:"date"`
	URL       string    `json:"url,omitempty"` // 提交在托管上的页面
}

// Title 说明的标题行：第一行、去掉首尾空白（列提交时只给它，正文可能长达几万字）
func (c Commit) Title() string {
	title, _, _ := strings.Cut(c.Message, "\n")
	return strings.TrimSpace(title)
}

// MaxCommitTitleRunes 列提交时标题行最多给多少个字符（标题行本身也可能很长）
const MaxCommitTitleRunes = 200

// ShortTitle 列提交时给的标题行：超过 MaxCommitTitleRunes 个字符的截短并接上「…」，clipped 表示截短过
func (c Commit) ShortTitle() (title string, clipped bool) {
	title = c.Title()
	if utf8.RuneCountInString(title) <= MaxCommitTitleRunes {
		return title, false
	}
	return truncate.Runes(title, MaxCommitTitleRunes, "…"), true
}

// CommitFile 一个提交（或一次比较）改了的一个文件
type CommitFile struct {
	Path         string
	PreviousPath string // 改名时的旧路径
	Status       string // added / modified / removed / renamed / copied / changed / unchanged
	Additions    int
	Deletions    int
	Patch        string // 统一差异格式的片段；二进制或太大时为空
}

// CommitDetail 一个提交，带改了的文件
type CommitDetail struct {
	Commit
	Files []CommitFile
	// FilesClipped GitHub 分页了（一页最多 300 个文件），这里只有第一页
	FilesClipped bool
}

// 比较两个提交的状态（head 相对 base）
const (
	CompareAhead     = "ahead"     // head 在 base 之后（包含 base）
	CompareIdentical = "identical" // 同一个提交
	CompareBehind    = "behind"    // head 在 base 之前
	CompareDiverged  = "diverged"  // 分叉了
)

// Comparison base...head
type Comparison struct {
	Status   string
	AheadBy  int
	BehindBy int
	// Commits base 之后到 head 为止的提交（不含 base，按时间从旧到新）；Truncated = GitHub 没全给（一次最多 250 个）
	Commits   []Commit
	Truncated bool
	// Files 两个提交之间改了的文件（GitHub 最多给 300 个，只在第一页）
	Files []CommitFile
}

// Tree 一个提交下的全部文件路径
type Tree struct {
	SHA       string
	Paths     []string // 只有文件（blob），不含目录
	Truncated bool     // GitHub 给不全（递归目录树有上限）
}

// File 一个文件
type File struct {
	Path    string
	Ref     string
	Content string
	Size    int
}

// BlameRange 按行追溯的一段：[StartLine, EndLine]（从 1 起）最后由 Commit 改
type BlameRange struct {
	StartLine, EndLine int
	Commit             Commit
}

// CodeSearchResult 代码搜索命中的一个文件
type CodeSearchResult struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// CommitQuery 列提交的条件
type CommitQuery struct {
	Ref          string // 提交号或分支名；空 = 默认分支
	Path         string // 只列改了这个文件或目录的；空 = 全部
	Since, Until time.Time
	Limit        int // 1–100
}

// ShortSHA 提交号前 7 位（读一次提交的工具也收这个长度）；本来就不到 7 位的原样
func ShortSHA(sha string) string {
	if len(sha) > 7 {
		return sha[:7]
	}
	return sha
}

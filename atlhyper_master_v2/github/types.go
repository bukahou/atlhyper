// atlhyper_master_v2/github/types.go
// GitHub 集成模块 — 类型定义
package github

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"AtlHyper/common/truncate"
)

// ConnectionStatus GitHub 连接状态
type ConnectionStatus struct {
	// Configured 部署时给了 GitHub App 的凭据；没给时连不上，也没有其余 GitHub 接口
	Configured     bool   `json:"configured"`
	Connected      bool   `json:"connected"`
	AccountLogin   string `json:"accountLogin"`
	AvatarURL      string `json:"avatarUrl"`
	InstallationID int64  `json:"installationId"`
}

// Repository 仓库信息
type Repository struct {
	FullName      string `json:"fullName"`
	DefaultBranch string `json:"defaultBranch"`
	Private       bool   `json:"private"`
}

// AuthorizedRepo 已授权仓库（含映射状态）
type AuthorizedRepo struct {
	Repository
	MappingEnabled bool `json:"mappingEnabled"`
}

// Commit 提交信息
type Commit struct {
	SHA       string    `json:"sha"`
	Message   string    `json:"message"`
	Author    string    `json:"author"`
	AvatarURL string    `json:"avatarUrl"`
	Date      time.Time `json:"date"`
	URL       string    `json:"url,omitempty"` // 提交在 GitHub 上的页面（只由比较、按时间列与读一个提交的方法填）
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

// CommitRange 两个提交之间的提交（按时间从旧到新）；Truncated = GitHub 没全给
type CommitRange struct {
	Commits   []Commit
	Truncated bool
}

// APIError GitHub API 回了非 200（调用方按 StatusCode 判断，⛔ 不比较文案）
type APIError struct {
	Path       string
	StatusCode int
	Body       string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("GitHub API %s: %d %s", e.Path, e.StatusCode, e.Body)
}

// IsNotFound GitHub 说没有这个东西（仓库、提交、分支）
func IsNotFound(err error) bool {
	var e *APIError
	return errors.As(err, &e) && e.StatusCode == http.StatusNotFound
}

// CodeSearchResult 代码搜索结果
type CodeSearchResult struct {
	Path    string `json:"path"`
	Content string `json:"content"`
}

// Config GitHub 客户端配置
type Config struct {
	AppID          int64
	AppSlug        string // GitHub App URL slug (e.g. "atlhyper")
	PrivateKeyPath string
	CallbackURL    string
}

// Installation GitHub App 安装记录
type Installation struct {
	InstallationID int64  `json:"installationId"`
	AccountLogin   string `json:"accountLogin"`
}

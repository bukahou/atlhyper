// atlhyper_master_v2/github/interfaces.go
// GitHub 集成模块 — 接口定义
package github

import (
	"context"
	"time"
)

// Client GitHub API 客户端接口
type Client interface {
	// App 认证
	GetInstallationToken(ctx context.Context) (string, error)

	// 仓库信息
	ListRepos(ctx context.Context, installationID int64) ([]Repository, error)
	IsPrivateRepo(ctx context.Context, repo string) (bool, error)
	ListTopDirs(ctx context.Context, repo, branch string) ([]string, error)
	ReadFile(ctx context.Context, repo, path, ref string) (string, error)

	// Code Intel
	ListCommits(ctx context.Context, repo, branch string, limit int) ([]Commit, error)
	// CompareCommits base 之后到 head 为止的提交（两端都要是提交号）
	CompareCommits(ctx context.Context, repo, base, head string) (*CommitRange, error)
	// ListCommitsInRange 一个分支（空 = 默认分支）在 [since, until] 里的提交，新的在前
	ListCommitsInRange(ctx context.Context, repo, branch string, since, until time.Time, limit int) ([]Commit, error)
	// GetCommit 一个提交（提交号 7–40 位十六进制），带完整说明
	GetCommit(ctx context.Context, repo, sha string) (*Commit, error)
	SearchCode(ctx context.Context, repo, query string) ([]CodeSearchResult, error)
}

// InstallationManager GitHub App 的安装管理（以 App JWT 身份调用，与上面的仓库读取能力分开）
type InstallationManager interface {
	AuthURL(state string) string
	SetInstallationID(id int64)
	GetAppOwner(ctx context.Context) (string, error) // App 所有者账号：只有它名下的安装才允许接入
	GetInstallationAccount(ctx context.Context, installationID int64) (string, error)
	ListInstallations(ctx context.Context) ([]Installation, error)
}

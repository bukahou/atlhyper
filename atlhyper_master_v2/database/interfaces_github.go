// interfaces_github.go GitHub 安装与仓库配置的仓库与方言接口。

package database

import (
	"context"
	"database/sql"
)

// ==================== GitHub Integration Repository 接口 ====================

// GitHubInstallationRepository GitHub App 安装记录接口
type GitHubInstallationRepository interface {
	Upsert(ctx context.Context, inst *GitHubInstallation) error
	Get(ctx context.Context) (*GitHubInstallation, error)
	Delete(ctx context.Context) error
}

// RepoConfigRepository 仓库映射配置接口
type RepoConfigRepository interface {
	Upsert(ctx context.Context, config *RepoConfig) error
	GetByRepo(ctx context.Context, repo string) (*RepoConfig, error)
	List(ctx context.Context) ([]*RepoConfig, error)
	Delete(ctx context.Context, repo string) error
}

// ==================== GitHub Integration Dialect 接口 ====================

// GitHubInstallDialect GitHub 安装 SQL 方言
type GitHubInstallDialect interface {
	Upsert(inst *GitHubInstallation) (query string, args []any)
	Select() (query string, args []any)
	Delete() (query string, args []any)
	ScanRow(rows *sql.Rows) (*GitHubInstallation, error)
}

// RepoConfigDialect 仓库配置 SQL 方言
type RepoConfigDialect interface {
	Upsert(config *RepoConfig) (query string, args []any)
	SelectByRepo(repo string) (query string, args []any)
	SelectAll() (query string, args []any)
	Delete(repo string) (query string, args []any)
	ScanRow(rows *sql.Rows) (*RepoConfig, error)
}

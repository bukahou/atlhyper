// interfaces_github.go GitHub 安装记录的仓库与方言接口。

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

// ==================== GitHub Integration Dialect 接口 ====================

// GitHubInstallDialect GitHub 安装 SQL 方言
type GitHubInstallDialect interface {
	Upsert(inst *GitHubInstallation) (query string, args []any)
	Select() (query string, args []any)
	Delete() (query string, args []any)
	ScanRow(rows *sql.Rows) (*GitHubInstallation, error)
}

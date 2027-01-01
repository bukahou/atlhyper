// interfaces_audit.go 审计记录的仓库与方言接口。

package database

import (
	"context"
	"database/sql"
	"time"
)

// ==================== Repository 接口 ====================

// AuditRepository 审计日志接口
type AuditRepository interface {
	Create(ctx context.Context, log *AuditLog) error
	List(ctx context.Context, opts AuditQueryOpts) ([]*AuditLog, error)
	Count(ctx context.Context, opts AuditQueryOpts) (int64, error)
	// DeleteBefore 删除早于 before 的审计记录，返回删除的行数
	DeleteBefore(ctx context.Context, before time.Time) (int64, error)
}

// AuditDialect 审计日志 SQL 方言
type AuditDialect interface {
	Insert(log *AuditLog) (query string, args []any)
	List(opts AuditQueryOpts) (query string, args []any)
	Count(opts AuditQueryOpts) (query string, args []any)
	DeleteBefore(before time.Time) (query string, args []any)
	ScanRow(rows *sql.Rows) (*AuditLog, error)
}

package database

import (
	"context"
	"time"
)

// AIAutonomy AtlHyper 能做到哪一步的存储（单行）；没有这一行时按默认（不生成方案、不自己执行、白名单空）
type AIAutonomy struct {
	ProposePlans  bool
	AutoExecute   bool
	AllowlistJSON string
	UpdatedAt     time.Time
	UpdatedBy     string
}

// AIAutonomyRepository AtlHyper 能做到哪一步
type AIAutonomyRepository interface {
	Get(ctx context.Context) (*AIAutonomy, error)
	Save(ctx context.Context, a *AIAutonomy) error
	// SaveWithTriggerMode 同一事务里改 role 的触发方式（只改这一列）并写档位；mode 为空时只写档位。
	// role 没有设置时什么都不写，返回 ErrAIRoleBudgetMissing
	SaveWithTriggerMode(ctx context.Context, a *AIAutonomy, role, mode string) error
}

// AIAutonomyDialect SQL 方言
type AIAutonomyDialect interface {
	Select() (query string, args []any)
	Upsert(a *AIAutonomy) (query string, args []any)
	// SetTriggerMode 只改一个 AI 用途的触发方式
	SetTriggerMode(role, mode string, at time.Time) (query string, args []any)
	ScanRow(row interface{ Scan(...any) error }) (*AIAutonomy, error)
}

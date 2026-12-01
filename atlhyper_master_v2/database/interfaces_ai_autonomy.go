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
}

// AIAutonomyDialect SQL 方言
type AIAutonomyDialect interface {
	Select() (query string, args []any)
	Upsert(a *AIAutonomy) (query string, args []any)
	ScanRow(row interface{ Scan(...any) error }) (*AIAutonomy, error)
}

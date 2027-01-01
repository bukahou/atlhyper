package database

import (
	"context"
	"time"
)

// NewUsual 一个服务的一项被人认作了新的平时（一行；含义见 aiops.NewUsual）
type NewUsual struct {
	ID         int64
	ClusterID  string
	ServiceKey string
	EntityKey  string
	Metric     string
	IncidentID string
	Numbers    string // aiops.WorseThanUsual 的 JSON
	P99Ms      float64
	AcceptedBy string
	AcceptedAt time.Time
	EndedAt    *time.Time // 还算数时为 nil
	EndReason  string
	EndedBy    string
}

// NewUsualRepository 被认作新的平时的几项
type NewUsualRepository interface {
	// Add 一起认下的几项同一个事务写入，填上各行的 ID
	Add(ctx context.Context, rows []*NewUsual) error
	// End 几项不算数了（同一个事务）；已经不算数的不改
	End(ctx context.Context, ids []int64, at time.Time, reason, by string) error
	// ListByIncident 从这一起认的，按写入的先后
	ListByIncident(ctx context.Context, incidentID string) ([]*NewUsual, error)
	// ListSince 还算数的，与 since 之后才不算数的（那一段的坏值不能当平时），按写入的先后
	ListSince(ctx context.Context, since time.Time) ([]*NewUsual, error)
}

// NewUsualDialect 新的平时的 SQL 方言
type NewUsualDialect interface {
	Insert(row *NewUsual) (query string, args []any)
	End(id int64, at time.Time, reason, by string) (query string, args []any)
	SelectByIncident(incidentID string) (query string, args []any)
	SelectSince(since time.Time) (query string, args []any)
	ScanRow(row interface{ Scan(...any) error }) (*NewUsual, error)
}

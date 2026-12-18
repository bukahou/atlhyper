package database

import (
	"context"
	"time"
)

// IncidentOwner 事件的处理人
type IncidentOwner struct {
	IncidentID string
	UserID     int64
	Name       string
	// ClaimedAt 认领 / 接手的时刻；Awaiting 时为转交的时刻
	ClaimedAt time.Time
	// Awaiting 转交给这个人、对方还没点「我来处理」（已指派，等待接手）
	Awaiting bool
}

// IncidentOwnerRepository 事件的处理人
type IncidentOwnerRepository interface {
	Get(ctx context.Context, incidentID string) (*IncidentOwner, error) // 没人认领时 (nil, nil)
	// GetMany 一批事件的处理人（事件编号 → 处理人；没人认领的不在里面）
	GetMany(ctx context.Context, incidentIDs []string) (map[string]*IncidentOwner, error)
	Set(ctx context.Context, owner *IncidentOwner) error
	Delete(ctx context.Context, incidentID string) error
	// SetWithTimeline 改处理人并记一条事件时间线，同一个事务：要么都写成，要么都不写
	SetWithTimeline(ctx context.Context, owner *IncidentOwner, entry *AIOpsIncidentTimeline) error
	// DeleteWithTimeline 清掉处理人并记一条事件时间线，同一个事务
	DeleteWithTimeline(ctx context.Context, incidentID string, entry *AIOpsIncidentTimeline) error
}

// IncidentOwnerDialect 处理人的 SQL 方言
type IncidentOwnerDialect interface {
	Select(incidentID string) (query string, args []any)
	SelectMany(incidentIDs []string) (query string, args []any)
	Upsert(o *IncidentOwner) (query string, args []any)
	Delete(incidentID string) (query string, args []any)
	ScanRow(row interface{ Scan(...any) error }) (*IncidentOwner, error)
}

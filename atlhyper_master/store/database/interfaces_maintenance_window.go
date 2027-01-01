package database

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

// 维护时段的两种
const (
	MaintenanceOnce   = "once"   // 一次性：起止时刻
	MaintenanceWeekly = "weekly" // 每周：星期几、几点、多长、时区
)

// MaintenanceWindow 一条维护时段：里面新出的问题按计划内的中断处理。什么时候生效由 maintenance 包算，不落库
type MaintenanceWindow struct {
	ID   int64
	Name string
	// 范围：空 = 不限；Subject 是主体键，与静默同一套匹配（shared/subject.Scope）
	ClusterID, Namespace, Subject string
	Kind                          string // Maintenance*
	// StartsAt、EndsAt 一次性的起止；每周的为 nil
	StartsAt, EndsAt *time.Time
	// 每周的：星期几（可多个）、当地时刻 HH:MM、多长、IANA 时区名；一次性的为空
	Weekdays        []time.Weekday
	StartTime       string
	DurationMinutes int
	TimeZone        string
	Enabled         bool
	CreatedBy       string
	CreatedAt       time.Time
	UpdatedAt       time.Time
}

var (
	// ErrMaintenanceWindowNotFound 维护时段不存在
	ErrMaintenanceWindowNotFound = errors.New("维护时段不存在")
	// ErrMaintenanceWindowLimitReached 维护时段的条数已到上限
	ErrMaintenanceWindowLimitReached = errors.New("维护时段的条数已达上限")
)

// MaintenanceWindowRepository 维护时段
type MaintenanceWindowRepository interface {
	// Create 新建并填上编号与时刻；已有 limit 条时不写，返回 ErrMaintenanceWindowLimitReached
	Create(ctx context.Context, window *MaintenanceWindow, limit int) error
	// GetByID 不存在时返回 (nil, nil)
	GetByID(ctx context.Context, id int64) (*MaintenanceWindow, error)
	// List 全部，先建的在前
	List(ctx context.Context) ([]*MaintenanceWindow, error)
	// Update 整体替换（创建人与创建时刻不变）；不存在 → ErrMaintenanceWindowNotFound
	Update(ctx context.Context, window *MaintenanceWindow) error
	// Delete 不存在 → ErrMaintenanceWindowNotFound
	Delete(ctx context.Context, id int64) error
}

// MaintenanceWindowDialect 维护时段 SQL 方言
type MaintenanceWindowDialect interface {
	// Insert 已有 limit 条时影响 0 行
	Insert(window *MaintenanceWindow, limit int, now time.Time) (query string, args []any, err error)
	Update(window *MaintenanceWindow, now time.Time) (query string, args []any, err error)
	SelectByID(id int64) (query string, args []any)
	SelectAll() (query string, args []any)
	Delete(id int64) (query string, args []any)
	ScanRow(rows *sql.Rows) (*MaintenanceWindow, error)
}

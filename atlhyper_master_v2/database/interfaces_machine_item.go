package database

import (
	"context"
	"database/sql"
	"time"
)

// MachineItemRef 一台不在 K8s 里的机器上看着的一样东西
type MachineItemRef struct {
	MachineID string
	Kind      string // timer / cron / container
	Name      string
	Owner     string // cron 的：用哪个用户跑的；其余为空
}

// MachineItem 看到过的一样东西
type MachineItem struct {
	MachineItemRef
	Quiet  bool // 有人让它不提醒
	SeenAt time.Time
	State  string // 这一种自己的记录（JSON）
}

// MachineItemRepository 机器上看着的东西
type MachineItemRepository interface {
	// ListLive 这几种的全部；吊销了的机器的不给
	ListLive(ctx context.Context, kinds ...string) ([]*MachineItem, error)
	// Save 有就改、没有就加；不动 Quiet
	Save(ctx context.Context, items []*MachineItem) error
	// SetQuiet 没有这一样时返回 ErrMachineItemNotFound
	SetQuiet(ctx context.Context, ref MachineItemRef, quiet bool) error
	Delete(ctx context.Context, refs []MachineItemRef) error
}

// MachineItemDialect SQL 方言
type MachineItemDialect interface {
	SelectLive(kinds []string) (query string, args []any)
	ScanRow(rows *sql.Rows) (*MachineItem, error)
	Upsert(item *MachineItem) (query string, args []any)
	UpdateQuiet(ref MachineItemRef, quiet bool) (query string, args []any)
	Delete(ref MachineItemRef) (query string, args []any)
}

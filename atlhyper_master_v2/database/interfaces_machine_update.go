package database

import (
	"context"
	"database/sql"
	"time"
)

// MachineUpdate 一台外面的机器最近的一次更新
type MachineUpdate struct {
	MachineID string
	ID        string // 这一次的编号，机器报回来时带着
	Version   string // 换成哪一版
	From      string // 换之前是哪一版
	AskedBy   string // 谁点的；自动的为空串
	AskedAt   time.Time
	Phase     string // machines/updates 的 Phase
	PhaseAt   time.Time
	Reason    string // 没有换成时
}

// MachineUpdateRepository 外面的机器的更新
type MachineUpdateRepository interface {
	// ListLive 没吊销的机器的
	ListLive(ctx context.Context) ([]*MachineUpdate, error)
	// Save 写几台的，一台一行，盖掉上一次的；remove 这几台的一并删掉。一起成、一起不成
	Save(ctx context.Context, rows []*MachineUpdate, remove []string) error
	// ListAuto 开着自动更新的集群
	ListAuto(ctx context.Context) ([]string, error)
	SetAuto(ctx context.Context, clusterID string, on bool) error
}

// MachineUpdateDialect SQL 方言
type MachineUpdateDialect interface {
	SelectLive() (query string, args []any)
	ScanRow(rows *sql.Rows) (*MachineUpdate, error)
	Upsert(u *MachineUpdate) (query string, args []any)
	Delete(machineID string) (query string, args []any)
	SelectAuto() (query string, args []any)
	ScanAuto(rows *sql.Rows) (*string, error)
	UpdateAuto(clusterID string, on bool) (query string, args []any)
}

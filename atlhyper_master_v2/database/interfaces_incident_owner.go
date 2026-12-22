package database

import (
	"context"
	"errors"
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

// IncidentOwnership 一起事件现在的处理人与处理人版本，两样是同一刻的
type IncidentOwnership struct {
	Owner   *IncidentOwner // 没人认领为 nil
	Version int64          // 从没改过处理人的（含加版本之前的事件）为 0
}

// IncidentOwnerRepository 事件的处理人
type IncidentOwnerRepository interface {
	Get(ctx context.Context, incidentID string) (*IncidentOwner, error) // 没人认领时 (nil, nil)
	// Ownerships 一批事件的处理人与版本（事件编号 → 两样），一条语句读出来：页面拿着版本去改处理人，
	// 版本要是另一次读到的，就能带着新版本、按旧处理人去改
	Ownerships(ctx context.Context, incidentIDs []string) (map[string]IncidentOwnership, error)
	Set(ctx context.Context, owner *IncidentOwner) error
	Delete(ctx context.Context, incidentID string) error
	// Change 有条件地改处理人，同一个事务：事件仍在进行（warning / incident）且处理人版本仍是 Expected 时版本前进一次，
	// 再写处理人（Owner 为 nil = 清掉）与一条时间线；每一步影响的行数不对整笔回滚。
	// 不成时：事件不存在 ErrOwnerIncidentMissing；不在进行中 ErrOwnerIncidentInactive；版本已变 ErrOwnerVersionChanged；
	// 要清掉而本来就没人 ErrOwnerAbsent
	Change(ctx context.Context, change OwnerChange) error
}

// OwnerChange 一次有条件的处理人变更
type OwnerChange struct {
	IncidentID string
	// Expected 提交的人看到的处理人版本（从没改过为 0）
	Expected int64
	// Owner 改成谁；nil = 放手（清掉处理人）
	Owner *IncidentOwner
	// Timeline 这一步在事件时间线上的那一条（必须写成）
	Timeline *AIOpsIncidentTimeline
}

var (
	// ErrOwnerIncidentMissing 没有这起事件
	ErrOwnerIncidentMissing = errors.New("没有这起事件")
	// ErrOwnerIncidentInactive 事件已经不在进行中
	ErrOwnerIncidentInactive = errors.New("事件已经不在进行中")
	// ErrOwnerVersionChanged 处理人版本已经不是提交的人看到的那个（期间有人认领、转交、接手或放手）
	ErrOwnerVersionChanged = errors.New("处理人已经变了")
	// ErrOwnerAbsent 要清掉处理人，而这起事件没人认领
	ErrOwnerAbsent = errors.New("这起事件没人认领")
	// ErrOwnerTimelineNotWritten 时间线那一条没有写进去（影响 0 行）
	ErrOwnerTimelineNotWritten = errors.New("处理人变更的时间线没有写进去")
)

// IncidentOwnerDialect 处理人的 SQL 方言
type IncidentOwnerDialect interface {
	Select(incidentID string) (query string, args []any)
	Upsert(o *IncidentOwner) (query string, args []any)
	Delete(incidentID string) (query string, args []any)
	ScanRow(row interface{ Scan(...any) error }) (*IncidentOwner, error)
	// SelectOwnerships 一批事件的处理人与版本：每个编号一行，一条语句
	SelectOwnerships(incidentIDs []string) (query string, args []any)
	ScanOwnership(row interface{ Scan(...any) error }) (incidentID string, o IncidentOwnership, err error)
	// AdvanceVersion 事件仍在进行、版本（没有那一行按 0）仍是 expected 时让版本前进一次；条件不成立时影响 0 行
	AdvanceVersion(incidentID string, expected int64) (query string, args []any)
	// SelectIncidentState 事件现在的状态（没有这起事件时没有行）；条件不成立时分辨原因用
	SelectIncidentState(incidentID string) (query string, args []any)
	// IncidentActive 状态算不算进行中（与 AdvanceVersion 里的条件同一个口径）
	IncidentActive(state string) bool
}

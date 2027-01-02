package database

import (
	"context"
	"time"
)

// PendingRecurrence 一次排进了事件写入队列、还没确认写进主库的复发（复发日志里的一行）。
// 重放时据此调 AIOpsIncidentRepository.RecordRecurrence：事件号 + RecurredAt 是幂等键
type PendingRecurrence struct {
	IncidentID string
	// RecurredAt 复发时间线的时刻（这一段开始出问题的时刻，秒精度）
	RecurredAt time.Time
	State      string // 复发后的状态
	EventType  string // 复发时间线的类型
	EntityKey  string // 复发时间线的实体
	Detail     string // 复发时间线的说明
	// JournaledAt 记进日志的时刻
	JournaledAt time.Time
}

// RecurrenceJournal 复发日志：主库写不进时照样写得进的一处，放在哪由主库是哪种数据库定（Engine.OpenRecurrenceJournal）。
// 主库是 SQLite 时是它旁边另一个文件，有自己的写锁——主库的写锁被别的事务一直占着时照样写得进。
// 复发排进写入队列时记一行，主库写成（或放弃）之后删掉；停机时还没写进主库的，下次启动在恢复进行中的事件之前补写
type RecurrenceJournal interface {
	// RecordPending 记一行；同一事件号 + 时刻已有时不重复记
	RecordPending(ctx context.Context, p PendingRecurrence) error
	// ClearPending 删掉这一行（没有时不报错）
	ClearPending(ctx context.Context, incidentID string, recurredAt time.Time) error
	// ListPending 剩下的全部，按记下的先后
	ListPending(ctx context.Context) ([]PendingRecurrence, error)
	// Close 关闭日志库
	Close() error
}

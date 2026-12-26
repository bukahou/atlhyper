package database

import (
	"context"
	"database/sql"
	"time"
)

// NotifyNotice 说明类消息：事件处理过程中人或 AtlHyper 做了什么（认领、转交、放手、方案的结果）。
// 发一次就完，没有持续与结束；路由用的严重度、主体在发出时从事件的告警上取下存在这里，之后告警怎么变都不影响它
type NotifyNotice struct {
	ID         string
	Kind       string // 说明的种类，见 alert.NoticeKind
	ClusterID  string
	IncidentID string
	Severity   string
	Subject    string            // 事件的主体键
	Title      string            // 事件告警的标题（送达记录里显示）
	Details    map[string]string // 结构化字段（谁、转给谁、留言、方案标题等），消息文字在渲染时由它写成
	CreatedAt  time.Time
}

// NotifyNoticeRepository 说明类消息
type NotifyNoticeRepository interface {
	Create(ctx context.Context, notice *NotifyNotice) error
	// Get 不存在时返回 (nil, nil)
	Get(ctx context.Context, id string) (*NotifyNotice, error)
	// ListUndelivered 这一种里还没有送达记录的（还在分组里等着发的），按创建时间
	ListUndelivered(ctx context.Context, kind string) ([]*NotifyNotice, error)
	// Delete 删一条；没有时什么也不做
	Delete(ctx context.Context, id string) error
	// DeleteBefore 删除创建时间早于 before 的，返回删除的行数
	DeleteBefore(ctx context.Context, before time.Time) (int64, error)
}

// NotifyNoticeDialect SQL 方言
type NotifyNoticeDialect interface {
	Insert(notice *NotifyNotice) (query string, args []any)
	SelectByID(id string) (query string, args []any)
	SelectUndelivered(kind string) (query string, args []any)
	DeleteByID(id string) (query string, args []any)
	DeleteBefore(before time.Time) (query string, args []any)
	ScanRow(row *sql.Row) (*NotifyNotice, error)
	ScanRows(rows *sql.Rows) (*NotifyNotice, error)
}

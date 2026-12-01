package database

import (
	"context"
	"database/sql"
	"time"
)

// ChangeEvent 一条变更记录（快照比对发现的）
type ChangeEvent struct {
	ID        string
	ClusterID string
	At        time.Time
	Kind      string // rollout / scale / config_changed / cronjob_started / job_finished / node_cordoned / node_uncordoned
	EntityKey string // namespace/type/name（集群级对象用 _cluster 占位）
	Detail    string // JSON：前后差别，不含配置内容
	Actor     string // 操作人；K8s 侧发现的为空
	Source    string // k8s
}

// ChangeEventQuery 变更记录的查询条件
type ChangeEventQuery struct {
	ClusterID string
	Since     time.Time // 含
	Until     time.Time // 不含；零值 = 不限
	EntityKey string    // 空 = 不限
	Kinds     []string  // 空 = 不限
	Limit     int
}

// ChangeEventRepository 变更记录
type ChangeEventRepository interface {
	// InsertBatch 一次写入多条（同一份快照比出来的），全部成功或全部不写
	InsertBatch(ctx context.Context, events []ChangeEvent) error
	// List 按时间倒序
	List(ctx context.Context, q ChangeEventQuery) ([]ChangeEvent, error)
	// Count 满足条件的总条数（不受 Limit 约束）
	Count(ctx context.Context, q ChangeEventQuery) (int64, error)
	// LatestByKind 每个对象最近一次某种变更的时间（实体键 → 时间）
	LatestByKind(ctx context.Context, clusterID, kind string) (map[string]time.Time, error)
	// DeleteBefore 删除早于 before 的记录，返回删除的行数
	DeleteBefore(ctx context.Context, before time.Time) (int64, error)
}

// ChangeEventDialect 变更记录的 SQL 方言
type ChangeEventDialect interface {
	Insert(e ChangeEvent) (query string, args []any)
	List(q ChangeEventQuery) (query string, args []any)
	Count(q ChangeEventQuery) (query string, args []any)
	LatestByKind(clusterID, kind string) (query string, args []any)
	DeleteBefore(before time.Time) (query string, args []any)
	ScanRow(rows *sql.Rows) (ChangeEvent, error)
}

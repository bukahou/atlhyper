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
	Actor     string // 操作人：K8s 侧发现的为空，Argo 手动同步时为 Argo 记下的发起人
	Source    string // k8s
	// Origin 谁做的（changes.Origin*）；早于记来源的记录为空串
	Origin string
	// CommandID 认出是 AtlHyper 下发的哪条指令造成的（这条指令在时间线上不再另列）；没有为空串
	CommandID string
	// ReleaseCheck 发布之后有没有变差（model.ReleaseCheck 的 JSON）；以前的发布、别的种类为空串
	ReleaseCheck string
}

// ChangeEventQuery 变更记录的查询条件
type ChangeEventQuery struct {
	ClusterID string
	Since     time.Time // 含
	Until     time.Time // 不含；零值 = 不限
	EntityKey string    // 空 = 不限
	Kinds     []string  // 空 = 不限
	// Namespace 只看这个命名空间里的对象；空 = 不限
	Namespace string
	// Origins 只看这些来源（早于记来源的记录是空串）；空 = 不限
	Origins []string
	Limit   int
	Offset  int
}

// ChangeEventRepository 变更记录
type ChangeEventRepository interface {
	// InsertBatch 一次写入多条（同一份快照比出来的），全部成功或全部不写
	InsertBatch(ctx context.Context, events []ChangeEvent) error
	// List 按时间倒序
	List(ctx context.Context, q ChangeEventQuery) ([]ChangeEvent, error)
	// Count 满足条件的总条数（不受 Limit 约束）
	Count(ctx context.Context, q ChangeEventQuery) (int64, error)
	// SetReleaseCheck 把一次发布的前后对比写到它（与合成同一次的那几条）上
	SetReleaseCheck(ctx context.Context, ids []string, check string) error
	// LatestByKind 每个对象最近一次某种变更的时间（实体键 → 时间）
	LatestByKind(ctx context.Context, clusterID, kind string) (map[string]time.Time, error)
	// DeleteBefore 删除早于 before 的记录，返回删除的行数
	DeleteBefore(ctx context.Context, before time.Time) (int64, error)
	// AbsorbedCommandIDs 这些指令里已被认作某条变更来源的（时间线上不再另列）
	AbsorbedCommandIDs(ctx context.Context, clusterID string, commandIDs []string) (map[string]bool, error)
}

// ChangeEventDialect 变更记录的 SQL 方言
type ChangeEventDialect interface {
	Insert(e ChangeEvent) (query string, args []any)
	List(q ChangeEventQuery) (query string, args []any)
	Count(q ChangeEventQuery) (query string, args []any)
	SetReleaseCheck(ids []string, check string) (query string, args []any)
	LatestByKind(clusterID, kind string) (query string, args []any)
	DeleteBefore(before time.Time) (query string, args []any)
	AbsorbedCommandIDs(clusterID string, commandIDs []string) (query string, args []any)
	ScanRow(rows *sql.Rows) (ChangeEvent, error)
}

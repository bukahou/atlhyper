// interfaces_cluster.go 集群、集群事件与指令历史的仓库与方言接口。

package database

import (
	"context"
	"database/sql"
	"time"
)

// ClusterEventRepository Event 持久化接口
type ClusterEventRepository interface {
	// 写入
	Upsert(ctx context.Context, event *ClusterEvent) error
	UpsertBatch(ctx context.Context, events []*ClusterEvent) error

	// 查询
	ListByCluster(ctx context.Context, clusterID string, opts EventQueryOpts) ([]*ClusterEvent, error)
	ListByInvolvedResource(ctx context.Context, clusterID, kind, namespace, name string) ([]*ClusterEvent, error)
	ListByType(ctx context.Context, clusterID, eventType string, since time.Time) ([]*ClusterEvent, error)

	// 告警服务专用
	GetLatestEventID(ctx context.Context) (int64, error)
	GetEventsSince(ctx context.Context, sinceID int64) ([]*ClusterEvent, error)

	// 清理
	DeleteBefore(ctx context.Context, clusterID string, before time.Time) (int64, error)
	DeleteOldest(ctx context.Context, clusterID string, keepCount int) (int64, error)

	// 统计
	CountByCluster(ctx context.Context, clusterID string) (int64, error)
	CountByHour(ctx context.Context, clusterID string, hours int) ([]HourlyEventCount, error)
	CountByHourAndKind(ctx context.Context, clusterID string, hours int) ([]HourlyKindCount, error)
}

// ClusterRepository 集群接口
type ClusterRepository interface {
	// Create 登记集群；集群 ID 已存在时返回 ErrClusterExists
	Create(ctx context.Context, cluster *Cluster) error
	// UpdateProfile 修改显示名与描述；集群未登记时返回 ErrClusterNotFound
	UpdateProfile(ctx context.Context, clusterID, name, description string) error
	// SetToken 写入新签发令牌的哈希，旧令牌随之失效；集群未登记时返回 ErrClusterNotFound
	SetToken(ctx context.Context, clusterID, tokenHash, tokenPrefix string, issuedAt time.Time) error
	// Delete 删除登记（令牌随之失效）；集群未登记时返回 ErrClusterNotFound
	Delete(ctx context.Context, clusterID string) error
	// GetByID 未登记时返回 (nil, nil)
	GetByID(ctx context.Context, clusterID string) (*Cluster, error)
	// GetByTokenHash 按令牌哈希查集群；哈希为空或查不到时返回 (nil, nil)
	GetByTokenHash(ctx context.Context, tokenHash string) (*Cluster, error)
	// List 全部已登记的集群，按集群 ID 排序
	List(ctx context.Context) ([]*Cluster, error)
}

// CommandHistoryRepository 指令历史接口
type CommandHistoryRepository interface {
	Create(ctx context.Context, cmd *CommandHistory) error
	// UpdateFrom 当前状态在 from 里时写入 cmd 的状态与结果；状态已被别处改过（影响 0 行）时返回 false、什么都不写。
	// 没有「不看状态就改」的写法：清理、撤回、超时与回执会同时来改同一行
	UpdateFrom(ctx context.Context, cmd *CommandHistory, from ...string) (bool, error)
	// RecordResult 把一份执行结果记进历史：还没有结论的写上，已有同样结论的不动，相反的另外留下（两条都在，以先存下的为准）。
	// 方案下发的指令，按 r.Note 在同一个事务里核对要不要补记进方案与事件时间线；同样的结论再来不再核对（同一条只补一次）
	RecordResult(ctx context.Context, r ResultRecord) (ResultOutcome, error)
	// Claim 交给 Agent 之前把这条指令从等待中记为执行中（at 是取走的时刻）。与撤回竞争同一行，只有一个会成
	Claim(ctx context.Context, cmdID string, at time.Time) (CommandClaim, error)
	// Revoke 还没被取走的指令记为已撤回；已经不是等待中时返回 false、什么都不写
	Revoke(ctx context.Context, cmdID, reason string, at time.Time) (bool, error)
	GetByCommandID(ctx context.Context, cmdID string) (*CommandHistory, error)
	ListByCluster(ctx context.Context, clusterID string, limit, offset int) ([]*CommandHistory, error)
	// 新增：带筛选条件的列表查询
	List(ctx context.Context, opts CommandQueryOpts) ([]*CommandHistory, error)
	Count(ctx context.Context, opts CommandQueryOpts) (int64, error)
	// DeleteBefore 删除创建时间早于 before 的历史，返回删除的行数。状态在 keepPlanStatuses 里的方案下发过的指令不删
	DeleteBefore(ctx context.Context, before time.Time, keepPlanStatuses []string) (int64, error)
}

// EventDialect 事件 SQL 方言
type EventDialect interface {
	Upsert(event *ClusterEvent) (query string, args []any)
	ListByCluster(clusterID string, opts EventQueryOpts) (query string, args []any)
	ListByInvolvedResource(clusterID, kind, namespace, name string) (query string, args []any)
	ListByType(clusterID, eventType string, since time.Time) (query string, args []any)
	DeleteBefore(clusterID string, before time.Time) (query string, args []any)
	CountByCluster(clusterID string) (query string, args []any)
	CountByHour(clusterID string, since time.Time) (query string, args []any)
	CountByHourAndKind(clusterID string, since time.Time) (query string, args []any)
	ScanRow(rows *sql.Rows) (*ClusterEvent, error)
	ScanHourlyCount(rows *sql.Rows) (*HourlyEventCount, error)
	ScanHourlyKindCount(rows *sql.Rows) (*HourlyKindCount, error)
}

// ClusterDialect 集群 SQL 方言
type ClusterDialect interface {
	Insert(cluster *Cluster, now time.Time) (query string, args []any)
	UpdateProfile(clusterID, name, description string, now time.Time) (query string, args []any)
	UpdateToken(clusterID, tokenHash, tokenPrefix string, issuedAt, now time.Time) (query string, args []any)
	Delete(clusterID string) (query string, args []any)
	SelectByID(clusterID string) (query string, args []any)
	SelectByTokenHash(tokenHash string) (query string, args []any)
	SelectAll() (query string, args []any)
	ScanRow(rows *sql.Rows) (*Cluster, error)
	// IsDuplicateKey 判断插入失败是否因为集群 ID 已存在
	IsDuplicateKey(err error) bool
}

// CommandDialect 指令历史 SQL 方言
type CommandDialect interface {
	Insert(cmd *CommandHistory) (query string, args []any)
	UpdateFrom(cmd *CommandHistory, from []string) (query string, args []any)
	Claim(cmdID string, at time.Time) (query string, args []any)
	// KeepConflict 留下与已存结果相反的那一份（只留第一份）
	KeepConflict(cmdID, resultJSON string, at time.Time) (query string, args []any)
	// Revoke 还没被取走（等待中）的指令记为已撤回，写明原因
	Revoke(cmdID, reason string, at time.Time) (query string, args []any)
	SelectByCommandID(cmdID string) (query string, args []any)
	SelectByCluster(clusterID string, limit, offset int) (query string, args []any)
	// 新增：带筛选条件的查询
	SelectWithOpts(opts CommandQueryOpts) (query string, args []any)
	CountWithOpts(opts CommandQueryOpts) (query string, args []any)
	DeleteBefore(before time.Time, keepPlanStatuses []string) (query string, args []any)
	ScanRow(rows *sql.Rows) (*CommandHistory, error)
}

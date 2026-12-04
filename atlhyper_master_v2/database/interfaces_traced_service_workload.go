package database

import (
	"context"
	"time"
)

// TracedServiceWorkload 链路里的一个服务名与采集器给它标的 Deployment（Master 记下的，见 serviceworkload 模块）
type TracedServiceWorkload struct {
	ClusterID  string
	Namespace  string
	Service    string // 链路里的服务名
	Deployment string
	// LastSeen 最近一次在链路里见到
	LastSeen time.Time
	// ConfirmedAt 最近一次确认这个 Deployment 还在（集群不再上报时据此清理）
	ConfirmedAt time.Time
}

// TracedServiceWorkloadKey 一行的键
type TracedServiceWorkloadKey struct {
	ClusterID string
	Namespace string
	Service   string
}

// Key 这一行的键
func (w TracedServiceWorkload) Key() TracedServiceWorkloadKey {
	return TracedServiceWorkloadKey{ClusterID: w.ClusterID, Namespace: w.Namespace, Service: w.Service}
}

// TracedServiceWorkloadRepository 链路服务名与 Deployment 的对应
type TracedServiceWorkloadRepository interface {
	// ListAll 全部行（启动时读回）
	ListAll(ctx context.Context) ([]TracedServiceWorkload, error)
	// Upsert 一批行，同一个键整行替换；一个事务里写完，失败时一行都不写
	Upsert(ctx context.Context, rows []TracedServiceWorkload) error
	// Delete 一批键；一个事务里删完
	Delete(ctx context.Context, keys []TracedServiceWorkloadKey) error
	// DeleteConfirmedBefore 删掉 before 之前就再没确认过的行，返回删除的行数
	DeleteConfirmedBefore(ctx context.Context, before time.Time) (int64, error)
}

// TracedServiceWorkloadDialect 链路服务名与 Deployment 对应的 SQL 方言
type TracedServiceWorkloadDialect interface {
	SelectAll() (query string, args []any)
	Upsert(row TracedServiceWorkload) (query string, args []any)
	Delete(key TracedServiceWorkloadKey) (query string, args []any)
	DeleteConfirmedBefore(before time.Time) (query string, args []any)
	ScanRow(row interface{ Scan(...any) error }) (TracedServiceWorkload, error)
}

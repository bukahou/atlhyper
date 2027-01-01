package database

import (
	"context"
	"time"
)

// WorkloadImages 一个 StatefulSet / DaemonSet 上次见到的镜像（主控重启后认出停机期间的更新用，见 changes 模块）
type WorkloadImages struct {
	ClusterID string
	EntityKey string
	Images    string    // JSON，内容由 changes 定
	SeenAt    time.Time // 第一次见到这一组镜像的快照时刻
}

// WorkloadImagesRepository 每个对象一行
type WorkloadImagesRepository interface {
	ListByCluster(ctx context.Context, clusterID string) ([]WorkloadImages, error)
	// Save 写入（同一个对象整行替换）并删掉 gone 里已经不在的对象；一个事务里写完，失败时都不写
	Save(ctx context.Context, clusterID string, rows []WorkloadImages, gone []string) error
}

// WorkloadImagesDialect 工作负载上次见到的镜像的 SQL 方言
type WorkloadImagesDialect interface {
	ListByCluster(clusterID string) (query string, args []any)
	// Upsert 写进 clusterID 这个集群；row 里的 ClusterID 不看
	Upsert(clusterID string, row WorkloadImages) (query string, args []any)
	Delete(clusterID, entityKey string) (query string, args []any)
	// ScanRow 读 ListByCluster 的一行；ClusterID 不在查出来的列里，由调用方填
	ScanRow(row interface{ Scan(...any) error }) (WorkloadImages, error)
}

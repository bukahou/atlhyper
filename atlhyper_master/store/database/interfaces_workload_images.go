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

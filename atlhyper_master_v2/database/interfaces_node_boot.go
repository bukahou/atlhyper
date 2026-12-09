package database

import (
	"context"
	"time"
)

// NodeBoot 一台节点上次见到的开机编号与内核版本（判重启用，见 changes 模块）
type NodeBoot struct {
	ClusterID     string
	Node          string
	BootID        string // 旧版 Agent 不带时为空串
	KernelVersion string
	SeenAt        time.Time // 记下这一行的快照时刻
}

// NodeBootRepository 节点上次见到的开机编号与内核版本：每台节点一行
type NodeBootRepository interface {
	// ListByCluster 某个集群的全部行（主控启动后第一次比对前读回）
	ListByCluster(ctx context.Context, clusterID string) ([]NodeBoot, error)
	// Upsert 一批行，同一台节点整行替换；一个事务里写完，失败时一行都不写
	Upsert(ctx context.Context, rows []NodeBoot) error
}

// NodeBootDialect 节点开机编号的 SQL 方言
type NodeBootDialect interface {
	ListByCluster(clusterID string) (query string, args []any)
	Upsert(row NodeBoot) (query string, args []any)
	ScanRow(row interface{ Scan(...any) error }) (NodeBoot, error)
}

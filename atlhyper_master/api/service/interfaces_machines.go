package service

import (
	"context"

	"AtlHyper/atlhyper_master/shared/model"
)

// 机器与中间件自己现在怎样

// QueryMachines 不在 K8s 里的机器
type QueryMachines interface {
	// ListMachines 一个集群下面的，按名字排
	ListMachines(ctx context.Context, clusterID string) (*model.MachineList, error)
	// GetMachine 一台的详情；没有这台时为 nil
	GetMachine(ctx context.Context, id string) (*model.MachineDetail, error)
}

// QueryHome 总览上的两张表
type QueryHome interface {
	// GetHomeApps 各应用（按应用与环境各一行）；还没有快照时返回 (nil, nil)，没查到时 model.ErrSnapshotNotReady
	GetHomeApps(ctx context.Context, clusterID string) (*model.HomeApps, error)
	ListMachineRows(ctx context.Context, clusterID string) (*model.MachineRows, error) // 节点页那张表：节点与外面的机器一起，有事的在前
	// GetHomeMachines K8s 节点与不在 K8s 里的机器
	GetHomeMachines(ctx context.Context, clusterID string) (*model.HomeMachines, error)
}

// QueryMiddleware 集群里的数据库与缓存自己的状态
type QueryMiddleware interface {
	// ListMiddleware 认得出的有哪几套、各自现在怎样，有事的在前；没有时说得出是哪一种没有。
	// 还没有收到过这个集群的快照时 model.ErrSnapshotNotReady
	ListMiddleware(ctx context.Context, clusterID string) (*model.MiddlewareList, error)
}

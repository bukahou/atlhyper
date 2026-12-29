// Package service 业务逻辑层
//
// Service 层封装业务逻辑，协调多个 Repository 调用。
// 上层 (Scheduler) 只依赖 Service 接口，不直接操作 Repository。
//
// 主要服务:
//   - SnapshotService: 集群快照采集
//   - CommandService: 指令执行
//   - ProbeService: 从外面打开对外域名
//   - PlatformCheckService: 集群底层（节点之间、etcd、DNS）
package service

import (
	"context"
	"time"

	"AtlHyper/model_v3/agentproto"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// SnapshotService 快照采集服务接口
type SnapshotService interface {
	// Collect 采集 K8s 资源快照；OTel 部分附上最近一次刷新好的结果，不在这里等 ClickHouse
	Collect(ctx context.Context) (*cluster.ClusterSnapshot, error)
	// RefreshOTel 刷新 OTel 概览（ClickHouse 查询）；由独立循环调用，ctx 取消即返回
	RefreshOTel(ctx context.Context)
}

// CommandService 指令执行服务接口
type CommandService interface {
	Execute(ctx context.Context, cmd *command.Command) *command.Result
}

// ProbeService 外部探测：从外面打开集群的对外域名，结果以 OpenTelemetry 指标发给采集器
type ProbeService interface {
	// RefreshTargets 重新合成探测目标（路由资源里的域名 + Master 上的配置）；拉不到配置时沿用上一次的
	RefreshTargets(ctx context.Context)
	// ProbeDue 探测到时间的目标并发出结果；ctx 取消即返回
	ProbeDue(ctx context.Context, now time.Time)
	// Close 发出最后一批并关掉导出连接
	Close(ctx context.Context) error
}

// PlatformCheckService 集群底层的检查：从 Agent 这台往外看节点之间通不通、etcd 与 DNS 答不答
type PlatformCheckService interface {
	// UpdateTargets 按刚采好的快照更新要查的东西；只从里面取，不留着它、不改它
	UpdateTargets(snapshot *cluster.ClusterSnapshot)
	// CheckOnce 查一轮；有时限，ctx 取消即返回
	CheckOnce(ctx context.Context)
	// Latest 最近一轮的结果（不可改）；还没查完第一轮时 CheckedAt 为零值
	Latest() *cluster.PlatformChecks
}

// MachineIntakeService 不在 K8s 里的机器送来的数据交给采集器
type MachineIntakeService interface {
	// Ready 采集器现在有没有收它们的地方
	Ready(ctx context.Context) bool
	// Forward 几批都交出去，各自怎样了（次序与 batches 一样）
	Forward(ctx context.Context, batches []agentproto.MachineBatch) []agentproto.MachineReceipt
}

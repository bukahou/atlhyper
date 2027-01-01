// Package podmetrics Pod 的资源曲线在 Master 这一侧：经 Agent 取 kubelet 统计里 Pod 一级的 CPU 与内存，
// 配上快照里的上限与申请量，组装成页面直接画的样子。服务详情、故障链的 Pod 一环、回答里的 Pod 卡片共用。
package podmetrics

import (
	"context"
	"errors"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// PodMetrics 对外的入口
type PodMetrics interface {
	// PodSeries 一个 Pod（不在快照里的旧 Pod 也查，只是没有上限）
	PodSeries(ctx context.Context, clusterID, namespace, pod, metric string, w Window) (*model.PodSeriesView, error)
	// WorkloadSeries 一个工作负载的所有 Pod；kind 为 deployment / statefulset / daemonset
	WorkloadSeries(ctx context.Context, clusterID, namespace, kind, name, metric string, w Window) (*model.PodSeriesView, error)
}

// Source 经 Agent 的只读查询（agentquery.Runner 满足）
type Source interface {
	RunInto(ctx context.Context, clusterID, action string, q command.QueryParams, ttl time.Duration, out any) error
}

// SnapshotReader 最新快照（datahub.Store 满足）
type SnapshotReader interface {
	GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error)
}

// 调用方按类型判断（⛔ 不比较文案）
var (
	ErrInvalidParams    = errors.New("参数不合格")
	ErrWorkloadNotFound = errors.New("快照里没有这个工作负载")
)

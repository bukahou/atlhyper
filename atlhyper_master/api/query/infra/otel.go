// OTel 快照/时间线查询实现
package infra

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model/cluster"
)

// OTelQuery OTel 快照 / 时间线与据此算出的指标视图：硬件健康、节点对比、信号新鲜度（满足 service.QueryOTel）
type OTelQuery struct {
	store datahub.Store
	// baselines 引擎的基线（节点详情的学习进度）；nil = 不给
	baselines baselineReader
	// logGaps 各集群日志平时最长的空档（日志新鲜度判断流用）；nil = 没学过，不判断流
	LogGaps LogGapReader
	// clocks 各集群的时钟与主控差多少；nil = 不知道，照快照里写的时刻
	Clocks ClockReader
	// telemetry 各集群监控数据断没断（存储还没就绪时，最后一条数据在什么时候只有它知道）；nil = 不知道
	Telemetry TelemetryGapReader
	// disks 各块盘大约哪天满；nil = 没接，数据盘只看还剩多少
	Disks DiskForecaster
	// health 每块盘的健康等；nil = 没接
	Health HealthSource
}

// GetOTelSnapshot 从内存快照中读取 OTel 数据
func (q *OTelQuery) GetOTelSnapshot(ctx context.Context, clusterID string) (*cluster.OTelSnapshot, error) {
	snapshot, err := q.store.GetSnapshot(clusterID)
	if err != nil || snapshot == nil {
		return nil, err
	}
	return snapshot.OTel, nil
}

// GetOTelTimeline 获取 OTel 时间线数据
func (q *OTelQuery) GetOTelTimeline(ctx context.Context, clusterID string, since time.Time) ([]cluster.OTelEntry, error) {
	return q.store.GetOTelTimeline(clusterID, since)
}

// baselineReader 读引擎里一个实体的基线（aiops.Engine 的一部分）
type baselineReader interface {
	GetBaseline(clusterID, entityKey string) *aiops.EntityBaseline
}

// NewOTelQuery 创建 OTelQuery；baselines 可为 nil（节点详情不给学习进度）
func NewOTelQuery(store datahub.Store, baselines baselineReader) *OTelQuery {
	return &OTelQuery{store: store, baselines: baselines}
}

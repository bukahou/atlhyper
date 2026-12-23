package repository

import (
	"context"

	"AtlHyper/model_v3/metrics"
)

// PacketDropRepository 各节点的网络层丢了多少包、为什么（每轮随快照上报，只给事件与调查作证据）
type PacketDropRepository interface {
	// RecentPacketDrops 没有采集这一项时 Nodes 为空，不算错
	RecentPacketDrops(ctx context.Context) (*metrics.PacketDrops, error)
}

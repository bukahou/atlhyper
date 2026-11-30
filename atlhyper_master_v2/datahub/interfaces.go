// atlhyper_master_v2/datahub/interfaces.go
// Store 接口定义
// Store 负责快照存储、Agent 状态和 Event 查询
package datahub

import (
	"time"

	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
)

// Store 数据存储接口
// 抽象层（当前只有内存实现，见 NewStore）
type Store interface {
	// ==================== 快照管理 ====================

	// SetSnapshot 存储集群快照
	SetSnapshot(clusterID string, snapshot *cluster.ClusterSnapshot) error

	// GetSnapshot 获取集群快照
	GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error)

	// ==================== Agent 状态 ====================

	// UpdateHeartbeat 更新 Agent 心跳
	UpdateHeartbeat(clusterID, version string) error

	// GetAgentStatus 获取 Agent 状态
	GetAgentStatus(clusterID string) (*agentmodel.AgentStatus, error)

	// ListAgents 列出所有 Agent
	ListAgents() ([]agentmodel.AgentInfo, error)

	// ==================== Event 查询 ====================

	// GetEvents 获取集群当前所有 Events
	GetEvents(clusterID string) ([]cluster.Event, error)

	// ==================== OTel 时间线 ====================

	// GetOTelTimeline 获取 OTel 时间线数据
	GetOTelTimeline(clusterID string, since time.Time) ([]cluster.OTelEntry, error)

	// ==================== 生命周期 ====================

	// Start 启动 Store
	Start() error

	// Stop 停止 Store
	Stop() error
}

// Config Store 配置
type Config struct {
	EventRetention    time.Duration // Event 保留时间
	HeartbeatExpire   time.Duration // 心跳过期时间
	SnapshotRetention time.Duration // OTel 快照时间线保留时间（默认 15min）
}

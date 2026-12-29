package machines

import (
	"context"
	"time"

	"AtlHyper/model_v3/agentproto"
)

// Intake 机器来的那一侧用（网关的 /ingest/）
type Intake interface {
	// Identify 出示的令牌是哪一台的；认不出时 ok 为假
	Identify(token string) (m Machine, ok bool)
	// Receive 收下一批：Station 说存下了才是 UploadStored
	Receive(ctx context.Context, m Machine, up Upload) UploadResult
	// StationReady 这个集群的 Station 现在在不在取
	StationReady(clusterID string) bool
	// CollectorConfig 这台机器上采集器的配置（YAML），里面没有令牌
	CollectorConfig(m Machine) ([]byte, error)
}

// Handover Station 来取的那一侧用（主控给 Station 的口）
type Handover interface {
	// TakeBatches 来取这个集群的，没有时最多等 wait
	TakeBatches(ctx context.Context, clusterID string, wait time.Duration) []agentproto.MachineBatch
	// SettleBatches 取走的几批各自怎样了
	SettleBatches(clusterID string, receipts []agentproto.MachineReceipt)
}

var (
	_ Intake   = (*Service)(nil)
	_ Handover = (*Service)(nil)
)

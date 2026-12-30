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
	// CollectPlan 这台机器上收什么，几行「键=值」，给安装脚本看
	CollectPlan(m Machine) string
	// CollectorConfig 这台机器上采集器的配置（YAML），里面没有令牌
	CollectorConfig(m Machine, part ConfigPart) ([]byte, error)
	// NoteInstalled 安装脚本装完之后送回来的几行
	NoteInstalled(ctx context.Context, m Machine, report string) error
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

package machines

import (
	"context"
	"time"

	"AtlHyper/atlhyper_agent/machineconfig"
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
	// CollectPlan 这台机器上收什么（machine.Plan），给安装脚本与机器上的 Agent 看
	CollectPlan(m Machine) string
	// CollectorConfig 早先装着官方采集器的机器要的配置（YAML），里面没有令牌
	CollectorConfig(m Machine, part machineconfig.OfficialPart) ([]byte, error)
	// NoteInstalled 机器上现在怎样（machine.Report）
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

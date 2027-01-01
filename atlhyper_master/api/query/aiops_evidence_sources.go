package query

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/apm"
	logmodel "AtlHyper/model_v3/log"
)

// 事件的证据在快照之外从哪里取

// ProbeHostReader 一个域名最近几次探测与证书（probes.Service 满足）
type ProbeHostReader interface {
	ProbeHost(ctx context.Context, clusterID, host string) (*model.ProbeHostEvidence, error)
}

// EvidenceAgentReader 经 Agent 取的接口统计、数据库语句统计、日志（chainsource.AgentEvidenceReader 满足）
type EvidenceAgentReader interface {
	Operations(ctx context.Context, clusterID string, from, to time.Time) ([]apm.OperationStats, error)
	DBStats(ctx context.Context, clusterID, namespace, service string, from, to time.Time) ([]apm.DBOperationStats, error)
	Logs(ctx context.Context, clusterID, namespace, service string, from, to time.Time, limit int) ([]logmodel.Entry, error)
}

// ProfileLister 一个服务的剖析，最近的在前（profiles.Service 满足）
type ProfileLister interface {
	List(ctx context.Context, clusterID, namespace, service string, env *string) (*model.ProfileList, error)
}

// PlanProfileReader 方案抓到的剖析（按要求者 plan:<方案编号>；profiles.Service 满足）；没有时为 nil
type PlanProfileReader interface {
	ByRequester(ctx context.Context, requestedBy string) (*model.Profile, error)
}

// RightsizingReader 容量页「申请的和实际用的」（capacity.Service 满足）
type RightsizingReader interface {
	Rightsizing(ctx context.Context, clusterID string) (*model.CapacityRightsizing, error)
}

// hardwareReader 各节点的硬件判定（OTelQuery 满足）
type hardwareReader interface {
	GetHardwareHealth(ctx context.Context, clusterID string) (*model.HardwareHealthResponse, error)
}

// EvidenceSources 故障链证据的各来源；都可选，没接上的那一类环只有快照里的几节
type EvidenceSources struct {
	ProbeHosts  ProbeHostReader
	Agent       EvidenceAgentReader
	Profiles    ProfileLister
	Rightsizing RightsizingReader
	// Programs 事件开始那会儿谁在用（程序名属内容级：只给单独那个要 programs.read 的接口用）
	Programs ProgramUsageReader
	// Errors 这起事件挂着哪几种错误（调查的上下文用同一处）
	Errors IncidentErrorReader
	// PlanProfiles 这起事件抓剖析的方案抓到的剖析（服务 / 运行时一环「这起事件抓的剖析」）
	PlanProfiles PlanProfileReader
}

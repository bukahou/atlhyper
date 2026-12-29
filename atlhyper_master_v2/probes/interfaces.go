// Package probes 外部探测在 Master 这一侧：配置的存储（Agent 拉）、页面的组装（经指令通道查 Agent，判断在这里）、
// 两项检测（打不开、证书快到期）要的每个域名的状态。
package probes

import (
	"context"
	"errors"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/probe"
)

// Probes 网关用
type Probes interface {
	List(ctx context.Context, clusterID string) (*model.ProbeList, error)
	Series(ctx context.Context, clusterID, host, window string) (*model.ProbeSeries, error)
	Config(ctx context.Context, clusterID string) (*model.ProbeConfigList, error)
	SetConfig(ctx context.Context, host string, in model.ProbeConfigInput, actor string) (*model.ProbeTargetView, error)
	// ConfirmOutside 记下（reachable 为假是撤回）有人从外面打开试过这个域名、打得开；只能是这个集群路由里的域名
	ConfirmOutside(ctx context.Context, clusterID, host string, reachable bool, actor string) error
}

// TargetSource Agent 拉配置用（agentsdk）
type TargetSource interface {
	Targets(ctx context.Context, clusterID string) ([]probe.Target, error)
}

// StatusReader 通知模块的两项检测用
type StatusReader interface {
	ProbeStatuses(ctx context.Context, clusterID string) ([]model.ProbeHostStatus, error)
}

// CommandRunner 下发查询指令并等结果（operations.CommandService 满足）
type CommandRunner interface {
	ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, timeout time.Duration) (*command.Result, error)
}

// SnapshotReader 集群最新的快照（datahub.Store 满足）：看 Agent 的探测结果发不发得出去
type SnapshotReader interface {
	GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error)
}

// RouteDomains 集群的对外域名（SLO 路由映射，database.SLORepository 满足）
type RouteDomains interface {
	GetAllRouteMappings(ctx context.Context, clusterID string) ([]*database.SLORouteMapping, error)
}

// 调用方按类型判断（⛔ 不比较文案）
var (
	ErrInvalidParams = errors.New("参数不合格")
)

// AgentQueryError Agent 执行了查询但失败，带失败类别（command 的结果代码）；原始错误只进日志
type AgentQueryError struct{ Code string }

func (e *AgentQueryError) Error() string { return "agent probe query failed: " + e.Code }

// ResultCode Agent 给的失败类别（agentquery.FailureOf 按它判超时）
func (e *AgentQueryError) ResultCode() string { return e.Code }

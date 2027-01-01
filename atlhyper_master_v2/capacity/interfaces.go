// Package capacity 容量（S6）：什么东西多久会用完（存储卷、节点内存、集群按内存申请量还能放多少），
// 以及每个工作负载申请的资源和实际用的差多少、该改成多少；建议经方案（A1）批准后执行。
//
// 几小时算一次、结果存库（capacity_results），页面只读结果。每天的最大值也存在结果里，
// 因为 ClickHouse 只留 7 天，而预测要看最近 30 天。
package capacity

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// Capacity 容量页（网关只认它）
type Capacity interface {
	Forecasts(ctx context.Context, clusterID string) (*model.CapacityForecastList, error)
	// ForecastDetail 没有这一项时返回 model.ErrCapacityNotFound
	ForecastDetail(ctx context.Context, clusterID, key string) (*model.CapacityForecastDetail, error)
	Rightsizing(ctx context.Context, clusterID string) (*model.CapacityRightsizing, error)
	// RefreshForecast 手动重算一项预测（只改写这一项），返回重算后的详情；没有这一项时返回 model.ErrCapacityNotFound，
	// 经 Agent 取数失败时返回 agentquery 的错误（model.ErrClusterOffline、*agentquery.AgentError 等）
	RefreshForecast(ctx context.Context, clusterID, key string) (*model.CapacityForecastDetail, error)
	// ProposePlan 按这个工作负载的建议建一个待批准的方案；没有建议返回 model.ErrCapacityNotFound，
	// 不能生成方案的对象类型返回 model.ErrCapacityNotPlanable；建议已失效、或当前快照里的原值 / Pod 数与算建议时不同返回
	// model.ErrCapacityStale；没有快照返回 model.ErrCapacityNoSnapshot；快照里找不到工作负载或容器返回 model.ErrCapacityTargetMissing；
	// 调低申请只有估算（证明不了中间一直有读数，见 RightsizingItem.LowerHeld）返回 model.ErrCapacityLowerUnproven
	ProposePlan(ctx context.Context, clusterID string, w model.CapacityWorkload, actor string) (*model.ActionPlan, error)
}

// CommandRunner 经 Agent 查 ClickHouse（operations.CommandService 满足）
type CommandRunner interface {
	ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, timeout time.Duration) (*command.Result, error)
}

// SnapshotReader 集群快照（申请与上限、可分配的内存）
type SnapshotReader interface {
	GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error)
}

// ClusterLister 要算哪些集群（上报过的 Agent）
type ClusterLister interface {
	ListAgents() ([]agentmodel.AgentInfo, error)
}

// NearLimitSource 内存一直贴着上限的各容器，最要紧的在前（aiops.Engine 满足）
type NearLimitSource interface {
	MemoryNearLimit(clusterID string) []aiops.MemoryNearLimit
}

// PlanProposer 方案服务（actions.PlanService 满足）
type PlanProposer interface {
	ProposeChange(ctx context.Context, clusterID, source string, change model.PlanChange, actor string) (*model.ActionPlan, error)
	// OpenByTarget 某个来源还没结束的方案：改的对象（实体键）→ 方案编号（与 ProposeChange 去重同一判法）
	OpenByTarget(ctx context.Context, clusterID, source string) (map[string]string, error)
	// ListSourcePlans 这个来源没结束的全部方案，与最近结束的 finished 份
	ListSourcePlans(ctx context.Context, clusterID, source string, finished int) (*model.PlanListing, error)
}

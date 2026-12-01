// Package actions 方案（A1）：AtlHyper 给出的一个具体改动，经人批准后执行、观察，没达标就改回去。
//
// 方案来自事件分析交的建议（带类型化改动的那几条）；批准后由 Master 代为下发指令（来源记为 web，批准的人在方案与审计里）。
// 观察在后台循环里做（每 30 秒；受同一个 ctx 取消）；Master 重启后，处在执行、观察、改回去中的方案接着处理。
package actions

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// Planner 方案的对外入口（网关与分析模块只认它）
type Planner interface {
	// ProposeFromReport 把分析报告里带类型化改动的建议建成待批准的方案；改动不合格的跳过并记日志
	ProposeFromReport(ctx context.Context, clusterID, incidentID string, reportID int64, proposals []model.InvestigationProposal) error
	// Approve 批准并执行（同一对象上已有方案在执行或观察时返回 model.ErrPlanTargetBusy）
	Approve(ctx context.Context, id, actor string) (*model.ActionPlan, error)
	// Keep 只要方案，不执行
	Keep(ctx context.Context, id, actor string) (*model.ActionPlan, error)
	Get(ctx context.Context, id string) (*model.ActionPlan, error)
	List(ctx context.Context, clusterID, incidentID string) ([]*model.ActionPlan, error)
}

// CommandRunner 下发指令并等结果（operations.CommandService 满足）
type CommandRunner interface {
	ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, timeout time.Duration) (*command.Result, error)
}

// SnapshotReader 集群快照（记原值、判成功条件用）
type SnapshotReader interface {
	GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error)
}

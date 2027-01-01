// Package postmortem 复盘（A4）：事件恢复后起草（大模型，第 1 档以上自动起草），处理人改、确认或标「这次不需要」。
//
// 四个时间（发现、通知、接手、恢复）平时按时间线、送达记录现算，确认时存一份。
// 没有复盘记录的事件按严重度推出默认状态，⛔ 不为读而写。
package postmortem

import (
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"context"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// Postmortems 复盘的对外入口（网关只认它）
type Postmortems interface {
	Get(ctx context.Context, incidentID string) (*model.Postmortem, error)
	// Update 改正文与后续事项；已确认的不能改
	Update(ctx context.Context, incidentID string, upd model.PostmortemUpdate) (*model.Postmortem, error)
	// Draft 在后台（重新）起草，立即返回（drafting = true）；同一起事件同时只起草一份。by 是点了起草的人（审计与指令的下发者）。
	// 现在的稿有人写过或改过时要 replaceEdited 为真（人确认过换掉），否则返回 model.ErrPostmortemEdited、什么都不做
	Draft(ctx context.Context, incidentID string, by toolbase.Actor, replaceEdited bool) (*model.Postmortem, error)
	Confirm(ctx context.Context, incidentID, actor string) (*model.Postmortem, error)
	Skip(ctx context.Context, incidentID, actor string) (*model.Postmortem, error)
}

// IncidentReader 事件详情（aiops.Engine 满足）
type IncidentReader interface {
	GetIncidentDetail(ctx context.Context, incidentID string) (*aiops.IncidentDetail, error)
}

// DeliveryReader 送达记录（算「通知」那个时间；database.NotifyDeliveryRepository 满足）
type DeliveryReader = database.NotifyDeliveryLister

// UserReader 后续事项的负责人
type UserReader interface {
	GetByID(ctx context.Context, id int64) (*database.User, error)
}

// Drafter 用大模型起草（事件分析模块满足）
type Drafter interface {
	// by 为 nil = AtlHyper 自己自动起草
	DraftPostmortem(ctx context.Context, incidentID string, times model.PostmortemTimes, by *toolbase.Actor) (*model.DraftedPostmortem, error)
}

// LevelSource 现在这一档 AtlHyper 能不能自己调模型（档位服务满足；0 档不自动起草）
type LevelSource interface {
	AutoModelCallsAllowed(ctx context.Context) (bool, error)
}

// ReportLister 一起事件的 AI 报告（database.AIReportRepository 满足）：判草稿起草之后有没有新的调查结论
type ReportLister interface {
	ListByIncident(ctx context.Context, incidentID string) ([]*database.AIReport, error)
}

// reportRoleAnalysis 深度分析（调查）的报告
const reportRoleAnalysis = "analysis"

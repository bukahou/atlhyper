// Package actions 方案（A1）：AtlHyper 给出的一个具体改动，经人批准后执行、观察，没达标就改回去。
//
// 方案来自事件分析交的建议（带类型化改动的那几条），2 档以上才建；批准后由 Master 代为下发指令（来源记为 web，批准的人在方案与审计里）。
// 3 档时白名单里的方案不等批准直接执行（批准人记为 atlhyper，另写一条来源为 ai 的审计），其余照 2 档。
// 观察在后台循环里做（每 30 秒；受同一个 ctx 取消）；Master 重启后，处在执行、观察、改回去中的方案接着处理。
package actions

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
)

// Planner 方案的对外入口（网关与分析模块只认它）
type Planner interface {
	// ProposeFromReport 把分析报告里带类型化改动的建议建成待批准的方案；改动不合格或建不出的（如回到上一次的镜像定不出镜像）
	// 只跳过那一条并记日志，别的照建
	ProposeFromReport(ctx context.Context, clusterID, incidentID string, reportID int64, proposals []model.InvestigationProposal) error
	// ProposeForApproval 同 ProposeFromReport，但一律留在待批准：白名单里的也不自己执行，原因记进事件时间线。
	// 用在依据是事件恢复之前查的、又出问题后才补建的方案
	ProposeForApproval(ctx context.Context, clusterID, incidentID string, reportID int64, proposals []model.InvestigationProposal) error
	// SupersedeProposals 事件有了新的调查结论（reportID）：更早报告里还待批准的方案作废（superseded）；已批准的不动
	SupersedeProposals(ctx context.Context, clusterID, incidentID string, reportID int64) error
	// Approve 批准并执行（同一对象上已有方案在执行或观察时返回 model.ErrPlanTargetBusy；集群最新快照里找不到改动的对象或容器时
	// 返回 model.ErrPlanTargetMissing，核对不了时照旧执行；来源的调查已被更新的调查取代时方案作废、返回 model.ErrPlanSuperseded；
	// 核对之后、写入批准的那一刻挂的事件刚关闭时方案作废、返回 model.ErrPlanExpired，刚恢复或又复发时返回 model.ErrPlanIncidentRecovered / ErrPlanIncidentChanged）。
	// 自动执行要的几项缺了也照常执行，缺的几项记在返回方案的 ApprovalGaps 里。返回的方案里「执行中」那一步带着下发的指令编号
	Approve(ctx context.Context, id string, actor model.PlanActor) (*model.ActionPlan, error)
	// Keep 只要方案，不执行
	Keep(ctx context.Context, id, actor string) (*model.ActionPlan, error)
	// Withdraw 撤回批准了、指令还没被 Agent 取走的方案：指令不再交出去，方案结束为已撤回。
	// 已被取走时返回 model.ErrPlanCommandTaken（照常执行与观察）；不在执行中的返回 model.ErrPlanState
	Withdraw(ctx context.Context, id, actor string) (*model.ActionPlan, error)
	// Verify 有人核实了待核实的方案：写下实际生效了没有与看到了什么，结论不改，进事件时间线；同一对象从此放开。
	// 内容不合格返回 model.ErrPlanVerifyInvalid；没有待核实、还没结束或刚被别人核实过返回 model.ErrPlanNotToVerify
	Verify(ctx context.Context, id, actor string, req model.PlanVerifyRequest) (*model.ActionPlan, error)
	// ProposeChange 按给定的改动建一个待批准的方案（同一对象上已有同一来源、还没结束的时返回它）
	ProposeChange(ctx context.Context, clusterID, source string, change model.PlanChange, actor string) (*model.ActionPlan, error)
	// ProposeProfile 规则建一个「抓一次剖析」的方案挂到事件上（2 档以上才建；同一起事件同一个服务只建一次，已有时返回它；
	// 3 档且在白名单里时不等批准直接抓）
	ProposeProfile(ctx context.Context, clusterID, incidentID string, change model.PlanChange, reason model.Phrase) (*model.ActionPlan, error)
	// CheckTarget 改动的对象与容器在不在这个集群的最新快照里、回到上一次的镜像定不定得出镜像（交报告时核对）；
	// 核对不了时 Skipped 不为空，快照读不到时返回错误
	CheckTarget(clusterID string, c model.PlanChange) (model.ChangeTargetCheck, error)
	Get(ctx context.Context, id string) (*model.ActionPlan, error)
	// ListPlans 一起事件的方案（incidentID 空 = 整个集群）：没结束的全给，已结束的最多 finished 份（没给的几份另写明），
	// 另带同一对象上一起事件留下、没有自动改回的
	ListPlans(ctx context.Context, clusterID, incidentID string, finished int) (*model.PlanListing, error)
	// ListUnverified 这个集群里待核实、已结束的方案（不论挂没挂事件），新的在前
	ListUnverified(ctx context.Context, clusterID string) ([]*model.ActionPlan, error)
	// HasProposed 这起事件有没有待批准的方案
	HasProposed(ctx context.Context, clusterID, incidentID string) (bool, error)
	// OpenByTarget 某个来源还没结束的方案：改的对象（实体键）→ 方案编号。与 ProposeChange 去重同一判法：再提一次就会用它的那些
	OpenByTarget(ctx context.Context, clusterID, source string) (map[string]string, error)
	// ListSourcePlans 同 ListPlans，按来源取（容量页列从它生成的方案）；没有上一起留下的一项
	ListSourcePlans(ctx context.Context, clusterID, source string, finished int) (*model.PlanListing, error)
}

// ProfileCapturer 抓剖析的方案用的剖析服务（profiles.Service 满足）
type ProfileCapturer interface {
	// Targets 一个服务里能抓的 Pod（按名字排）
	Targets(ctx context.Context, clusterID, namespace, service string, env *string) (*model.ProfileTargets, error)
	// CaptureFor 替方案抓一次（指令编号、下发者说明、历史来源由方案给）
	CaptureFor(ctx context.Context, req model.ProfileCaptureRequest, by model.ProfileCaptureBy) (*model.Profile, error)
	// ByRequester 方案抓到的那次；没有（没抓到或过了保留期）为 nil
	ByRequester(ctx context.Context, requestedBy string) (*model.Profile, error)
}

// CommandRunner 指令入队与等结果分开（operations.CommandService 满足）：方案要先拿到指令编号再等
type CommandRunner interface {
	CreateCommand(ctx context.Context, req *model.CreateCommandRequest) (*model.CreateCommandResponse, error)
	WaitCommandResult(ctx context.Context, cmdID string, timeout time.Duration) (*command.Result, error)
	// WithdrawCommand 指令历史里已记为撤回的：从队列里拿掉、唤醒等结果的一方（mq.ErrWithdrawn）
	WithdrawCommand(cmdID string)
}

// CommandRecords 按指令号查指令历史（database.CommandHistoryRepository 满足）：结果没回来的重启核对后来有没有回执，
// 主控重启后接手时核对上一条指令
type CommandRecords interface {
	GetByCommandID(ctx context.Context, cmdID string) (*database.CommandHistory, error)
}

// SnapshotReader 集群快照（记原值、判成功条件用）
type SnapshotReader interface {
	GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error)
}

// IncidentReader 方案挂的事件（database.AIOpsIncidentRepository 满足）：判它关没关；没有这起事件时 (nil, nil)
type IncidentReader interface {
	GetByID(ctx context.Context, id string) (*database.AIOpsIncident, error)
}

// EntityIncidentLister 与某个对象相关的事件，按开始时间从新到旧（database.AIOpsIncidentRepository 满足）
type EntityIncidentLister interface {
	ListByEntity(ctx context.Context, clusterID string, entityKeys []string, since time.Time) ([]*database.AIOpsIncident, error)
}

// ReportLister 一起事件的调查报告（database.AIReportRepository 满足）
type ReportLister interface {
	ListByIncident(ctx context.Context, incidentID string) ([]*database.AIReport, error)
}

// IncidentRouting 调查给的方案挂哪起事件：Entities 找改动的对象自己的那起事件（没接上时一律挂调查所在的事件）；
// Reports 认一份方案是哪起事件的调查给的 —— 新结论作废的是这起事件的调查更早给的方案，不论挂在哪起事件上
// （没接上时只作废挂在这起事件上的）；执行前也按它核对报告的依据与是不是最新（没接上时这两项核对不了，自动执行不做）
type IncidentRouting struct {
	Entities EntityIncidentLister
	Reports  ReportSource
}

// IncidentTimeline 方案的批准、执行与结果记进挂的那起事件的时间线（database.AIOpsIncidentRepository 满足）
type IncidentTimeline interface {
	AddTimeline(ctx context.Context, entry *database.AIOpsIncidentTimeline) error
	GetTimeline(ctx context.Context, incidentID string) ([]*database.AIOpsIncidentTimeline, error)
}

// PlanPolicy 档位决定的两件事：要不要把分析的改动建议建成方案、哪些方案不等批准直接执行
type PlanPolicy struct {
	Propose     bool                 // 2 档以上
	AutoExecute bool                 // 3 档
	Allowlist   []model.AutonomyRule // 3 档时生效
	// MaxAutoPerReport 一份报告最多自己执行几条（与设置页显示的「一次最多动几个对象」同一个数）
	MaxAutoPerReport int
}

// AutoApproves 这个改动能不能不等批准直接执行（3 档且在白名单里）
func (p PlanPolicy) AutoApproves(c model.PlanChange) bool {
	if !p.AutoExecute {
		return false
	}
	for _, r := range p.Allowlist {
		if r.Matches(c) {
			return true
		}
	}
	return false
}

// PolicySource 读档位（AutonomyService 满足）
type PolicySource interface {
	PlanPolicy(ctx context.Context) (PlanPolicy, error)
}

// AuditWriter 自己执行时记审计（database.AuditRepository 满足）
type AuditWriter interface {
	Create(ctx context.Context, log *database.AuditLog) error
}

// IncidentSignalReader 事件里出过的信号（database.AIOpsIncidentRepository 满足）
type IncidentSignalReader interface {
	GetSignals(ctx context.Context, incidentID string) ([]*database.AIOpsIncidentSignal, error)
}

// BaselineReader 实体的基线（aiops.Engine 满足）；没有时为 nil
type BaselineReader interface {
	GetBaseline(clusterID, entityKey string) *aiops.EntityBaseline
}

// ServiceMetricsReader 一个服务（命名空间 + 链路名 + 环境）在一段时间里的统计（经 Agent 现查；chainsource 满足）。
// env 为 nil = 不知道环境：这个命名空间与服务名只有一个环境有数据时取它，几个环境都有时认不准、为 nil（不猜）；
// 这段时间里没有它的请求时为 nil
type ServiceMetricsReader interface {
	ServiceStats(ctx context.Context, clusterID, namespace, service string, env *string, from, to time.Time) (*apm.APMService, error)
}

// CriteriaSources 按事件推成功条件、期满时判服务指标要的数。都没接上时每个方案只有默认的两条（改内存的另加「不再被 OOM 杀」）
type CriteriaSources struct {
	Signals   IncidentSignalReader
	Baselines BaselineReader
	Services  ServiceMetricsReader
}

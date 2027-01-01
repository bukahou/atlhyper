package incidents

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/api/query/incidents/chain"
	"AtlHyper/atlhyper_master/intake/datahub"
	"AtlHyper/atlhyper_master/investigate/ai/toolbase"
	"AtlHyper/atlhyper_master/investigate/investigation"
	"AtlHyper/atlhyper_master/services/entrypath"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// AIOpsQuery AIOps 风险、依赖图、基线、事件与 AI 报告查询（满足 service.QueryAIOps）；事件详情按快照补成员状态
type AIOpsQuery struct {
	StartedAt    time.Time                             // Master 这次启动的时刻（变更记录从这时起才连续）
	Owners       database.IncidentOwnerRepository      // 可选：事件的处理人（处理流程模块写）
	Conditions   database.AlertConditionRepository     // 可选：告警条件（条件开立的事件补名字）
	Targets      ConditionTargetDescriber              // 可选：条件盯的对象（事件详情、AI 的事件工具）
	Postmortems  database.IncidentPostmortemRepository // 可选：复盘状态
	Deliveries   database.NotifyDeliveryLister         // 可选：没人认领的事件，通知发出去多久了
	PodSeries    chain.PodSeriesReader                 // 可选：故障链 Pod 一环的内存曲线
	ProbeSeries  chain.ProbeSeriesReader               // 可选：故障链「外部」一行的探测曲线
	History      chain.HistoryReader                   // 可选：快照盖不住时间轴时，服务、入口、依赖行的历史曲线
	Runtime      chain.RuntimeSeriesReader             // 可选：故障链「运行时」一行的曲线
	Watch        WatchStartReader                      // 可选：从什么时候开始看这个集群（再往前没在看，不能说成没有事件）
	Changes      changeLister                          // 可选：故障链底部「这段时间的变更和作业」
	EntryPaths   entrypath.IncidentPaths               // 可选：入口事件的路径（路径上组件的变更算有关）
	Evidence     EvidenceSources                       // 可选：故障链证据在快照之外的几样数
	Plans        incidentPlanLister                    // 可选：没人认领就恢复的事件，看有没有达标的方案（按方案恢复）
	PlanTitles   planGetter                            // 可选：审计「对象」一栏的方案标题
	Hardware     hardwareReader                        // 节点一环的硬件检查（同一个 QueryService 的 OTelQuery）
	store        datahub.Store
	aiopsEngine  aiops.Engine
	aiopsAI      incidentAnalyzer // nil = AI 增强没启用
	aiReportRepo database.AIReportRepository
	ToolView     toolbase.ViewPolicy // 调查步骤读回的规则（与对话消息同一份；零值 = 不过期，权限与占位照裁）
	ErrorNames   ErrorGroupNamer     // 可选：调查步骤按指纹查错误时写这种错误的名字；nil = 写指纹的前 8 位
}

// ErrorGroupNamer 错误指纹 → 这种错误在步骤里写的名字（errorgroups.Service 满足）；库里没有时 ok = false
type ErrorGroupNamer interface {
	ErrorGroupName(ctx context.Context, clusterID, fingerprint string) (string, bool)
}

// incidentPlanLister 挂在事件上的方案（database.ActionPlanRepository 满足）
type incidentPlanLister interface {
	List(ctx context.Context, q database.ActionPlanQuery) ([]*database.ActionPlan, error)
	Steps(ctx context.Context, planID string) ([]database.ActionPlanStep, error)
}

// planGetter 按编号取一个方案（database.ActionPlanRepository 满足）
type planGetter interface {
	Get(ctx context.Context, id string) (*database.ActionPlan, error) // 没有时 (nil, nil)
}

// incidentAnalyzer 事件的 AI 摘要与深度分析状态（实现：investigate/investigation.Enricher）
type incidentAnalyzer interface {
	Summarize(ctx context.Context, incidentID string) (*investigation.SummarizeResponse, error)
	// AnalysisStatus 正在查的那一次与它的各步（内存）
	AnalysisStatus(incidentID string) (investigation.AnalysisJob, bool)
	// LatestAnalysisFailure 最近一次没查完的深度分析（事件时间线里记下的；没有为 nil）
	LatestAnalysisFailure(ctx context.Context, incidentID string) (*aiops.InvestigationFailedDetail, error)
	// LatestBudgetSkip 最近一次因深度分析的额度用完没有自动调查（事件时间线里记下的；没有为 nil）
	LatestBudgetSkip(ctx context.Context, incidentID string) (*aiops.InvestigationSkip, error)
}

// NewAIOpsQuery 创建 AIOpsQuery
func NewAIOpsQuery(store datahub.Store, aiopsEngine aiops.Engine, aiopsAI *investigation.Enricher, aiReportRepo database.AIReportRepository) *AIOpsQuery {
	q := &AIOpsQuery{store: store, aiopsEngine: aiopsEngine, aiReportRepo: aiReportRepo}
	if aiopsAI != nil { // 不把 nil 指针装进接口（装进去就不等于 nil 了）
		q.aiopsAI = aiopsAI
	}
	return q
}

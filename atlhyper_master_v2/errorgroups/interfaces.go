// Package errorgroups 错误合并（S4）：同一种错误（服务 + 错误类型 + 出错的操作）合成一条，
// 标明新出现、又出现、变多还是持续，并给出错的位置、出错的请求有什么共同点、样例与以前出现过的几回。
//
// 每分钟经 Agent 查一次刚过去那一段的分组计数，记下每一种的第一次 / 最近一次与每一回（库里）；
// 页面上的次数、曲线、样例按需经 Agent 查（带短缓存，同时到达的相同查询只发一条指令）。
package errorgroups

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	agentmodel "AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/testtools"
)

// ErrorGroups 对外入口（网关与每页结论只认它）
type ErrorGroups interface {
	List(ctx context.Context, q ListQuery) (*model.ErrorGroupList, error)
	Detail(ctx context.Context, q DetailQuery) (*model.ErrorGroupDetail, error)
	// MarkKnown 标为已知；没有这一种时返回 model.ErrErrorGroupNotFound
	MarkKnown(ctx context.Context, clusterID, fingerprint, actor string) error
}

// ListQuery 列表的条件；[From, To) 最多 7 天
type ListQuery struct {
	ClusterID string
	From, To  time.Time
	Service   string // 空 = 全部服务
	// Namespace 与 Service 一起用：只要这个服务命名空间里的（指向空串 = 没有命名空间的）；nil = 不分命名空间（只带服务名的旧链接）
	Namespace *string
	State     string // 空 = 全部状态；否则只留这一种状态的
	Class     string // 空 = 两类都要；model.ErrorClassServer / ErrorClassClient 只要这一类
	// Env 只要这个环境的（指向空串 = 没报环境的）；nil = 全部环境
	Env *string
	// EnvGroup 只要这一组环境的（apm.EnvGroupOf）；空 = 不按组筛
	EnvGroup string
	// CanReadContent 调用者有 traces.read：给样例信息原文
	CanReadContent bool
	// Hidden 测试工具名单：名单命名空间里的错误不列、不算进任何计数（交给 AtlHyper 自己的 AI 时带；空 = 都算）
	Hidden testtools.List
	// FreshFirst 新出现、又出现、变多的在前（页面的清单）；不给时同类里按次数
	FreshFirst bool
}

// DetailQuery 详情的条件
type DetailQuery struct {
	ClusterID   string
	Fingerprint string
	From, To    time.Time
	// CanReadContent 有 traces.read：堆栈、样例；CanReadLogs 有 logs.read：样例请求的日志
	CanReadContent, CanReadLogs bool
	// WithIncident 带上挂着的那起事件与它查到哪一步（详情页要；另两个调用方自己有事件的上下文，不要）；
	// CanReadInvestigation 有读调查结论的权限（model.InvestigationPermission）
	WithIncident, CanReadInvestigation bool
}

// IncidentProgress 一起事件的主体、阶段与调查查到哪一步（service/query 满足）；查不到这起事件时为 nil
type IncidentProgress interface {
	ErrorIncident(ctx context.Context, incidentID string, canReadInvestigation bool) *model.ErrorIncidentView
}

// CommandRunner 下发查询指令并等结果（operations.CommandService 满足）
type CommandRunner interface {
	ExecuteCommandSync(ctx context.Context, req *model.CreateCommandRequest, timeout time.Duration) (*command.Result, error)
}

// AgentLister 各集群的 Agent（datahub.Store 满足）：每分钟只查在线的集群
type AgentLister interface {
	ListAgents() ([]agentmodel.AgentInfo, error)
}

// IncidentReader 进行中的事件（aiops.Engine 满足）：一回开始时记下同一时间段的事件
type IncidentReader interface {
	GetIncidents(ctx context.Context, opts aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error)
	// ActiveImpactOwners 进行中事件的被连带对象：实体键 → 事件号
	ActiveImpactOwners(ctx context.Context, clusterID string) map[string]string
	// GetIncidentSignals 一起事件里各成员的异常信号：认这起事件的服务有没有错误率异常
	GetIncidentSignals(ctx context.Context, incidentID string) ([]aiops.MemberSignal, error)
}

// SnapshotReader 集群快照（datahub.Store 满足）：同一段时间被终止的容器
type SnapshotReader interface {
	GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error)
}

// ConditionWatchers 盯着某种错误的告警条件开的、还没关闭的事件（alertcond.Service 满足）：指纹 → 事件编号
type ConditionWatchers interface {
	WatchingIncidents(ctx context.Context, clusterID string) (map[string]string, error)
}

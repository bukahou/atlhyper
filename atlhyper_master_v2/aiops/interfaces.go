// atlhyper_master_v2/aiops/interfaces.go
// AIOps 引擎对外接口
package aiops

import (
	"context"
	"time"
)

// Engine AIOps 引擎接口
type Engine interface {
	// OnSnapshot 快照更新时触发（图更新 + 基线检测 + 风险评分 + 状态机评估）
	OnSnapshot(clusterID string)

	// GetGraph 获取指定集群的依赖图
	GetGraph(clusterID string) *DependencyGraph

	// GetGraphTrace 追踪指定实体的上下游链路
	GetGraphTrace(clusterID, fromKey, direction string, maxDepth int) *TraceResult

	// GetBaseline 获取指定实体的基线状态
	GetBaseline(clusterID, entityKey string) *EntityBaseline

	// GetClusterRisk 获取集群风险评分
	GetClusterRisk(clusterID string) *ClusterRisk
	// GetClusterRiskSeries 集群风险分 since 之后每分钟的点（按时间升序；读库失败返回 error）
	GetClusterRiskSeries(ctx context.Context, clusterID string, since time.Time) ([]RiskPoint, error)

	// GetEntityRisks 获取实体风险列表（支持排序和分页）
	GetEntityRisks(clusterID, sortBy string, limit int) []*EntityRisk

	// GetEntityRisk 获取单个实体的风险详情
	GetEntityRisk(clusterID, entityKey string) *EntityRiskDetail

	// GetIncidents 查询事件列表
	GetIncidents(ctx context.Context, opts IncidentQueryOpts) ([]*Incident, int, error)
	// OpenIncidents 没关闭的事件（警告 / 事件中 / 恢复观察中），按最近活动倒序；读库失败返回 error（不当成「没有」）
	OpenIncidents(ctx context.Context) ([]*Incident, error)
	// ExpectedInterruptions 计划内的中断：告警条件与自带检测开事件前问、每轮复查
	ExpectedInterruptions

	// GetIncidentDetail 获取事件详情
	GetIncidentDetail(ctx context.Context, incidentID string) (*IncidentDetail, error)
	// IncidentLinks 一起事件的归并关系：归到的源头与归到它下面的受影响事件（带路径与关联时刻），与 GetIncidentDetail 的 root / impacted 同一份
	IncidentLinks(ctx context.Context, clusterID, incidentID string) (root *IncidentLinkRef, impacted []IncidentLinkRef)
	// LinkedRoot 这一起现在归在哪个源头下（引擎这一轮的拓扑归并结果，与通知的源头覆盖同一份）；没归到源头下为空串
	LinkedRoot(incidentID string) string
	// AcceptNewUsual 人把一起「持续变差」的事件认作新的平时：现在变差的全部几项按认下的水平算平时，这一起就此关闭（不是恢复）。
	// seen 是提交的人看到的那几项，现在又多出来的不替他认。认不了时返回 ErrNewUsual* / model.ErrIncidentNotFound
	AcceptNewUsual(ctx context.Context, incidentID, by string, seen []NewUsualKey) error
	// UndoNewUsual 撤回：下一轮照原来的平时重新判，还差着的另开一起
	UndoNewUsual(ctx context.Context, incidentID, by string) error

	// GetIncidentSignals 事件里每个成员各自的异常指标（不按信号类型合并；取不到时返回 error）
	GetIncidentSignals(ctx context.Context, incidentID string) ([]MemberSignal, error)

	// GetIncidentStats 获取事件统计
	GetIncidentStats(ctx context.Context, clusterID string, since time.Time) *IncidentStats

	// GetIncidentPatterns 与这个实体相关的历史事件（主体是它或成员里有它）；读库失败返回错误，没有时为空
	GetIncidentPatterns(ctx context.Context, clusterID, entityKey string, since time.Time) ([]*IncidentPattern, error)

	// SubscribeTransitions 订阅事件变化（须在 Start 之前调用）。
	// 订阅者被同步调用：多数在处理快照的协程里，关闭类变化在引擎的定期检查协程里，都不拿着状态机的锁；
	// 各次调用先后有序、不会并发（都在事件写入队列的锁里）。只允许做「放进队列」这类不阻塞的事
	SubscribeTransitions(fn func(IncidentTransition))

	// RecordExternalTransition 引擎外（告警条件）开立 / 推进的事件：先落库，再发给订阅者，与状态机的变化走同一条路
	RecordExternalTransition(ctx context.Context, transition IncidentTransition, risk *SubjectRisk)

	// IncidentRecoveryStartedAt 事件最近一次进入恢复观察的时刻（时间线记的）；不在恢复观察或读不到时 ok = false
	IncidentRecoveryStartedAt(ctx context.Context, incidentID string) (time.Time, bool)

	// IncidentClearingSince 进行中（警告 / 事件中）的这起事件风险已降到清除门槛以下、正在等保持期进入恢复观察时，回落的时刻
	// （与事件页「已回落，确认中」同一个判断；状态机的，与接上的条件 / 自带检测的）；不是时 ok = false
	IncidentClearingSince(clusterID, subjectKey, incidentID string) (time.Time, bool)

	// MemoryFillingNow 这个工作负载「内存快到上限」现在的几个数；不在涨为 nil
	MemoryFillingNow(clusterID, subjectKey string) *MemoryFilling

	// MemoryNearLimit 内存一直贴着上限的各容器，最要紧的在前；只给人看，不开事件、不发通知
	MemoryNearLimit(clusterID string) []MemoryNearLimit

	// SetConditionClearing 接上条件与自带检测开的事件「已回到线内、等保持期」的进度（须在 Start 之前调用）：
	// 事件页、通知与自动调查的「已回落」与状态机的事件同一个判断；不接时只有状态机的
	SetConditionClearing(src ClearingSource)

	// SetProbeFailures 接上各域名最近读到的探测结果（被连带对象的域名一层用）；不接时那一类记成没取到
	SetProbeFailures(src ProbeFailureSource)

	// SetServiceHours 接上按整点小时的统计（须在 Start 之前调用）：「持续变差」拿前几天同一时刻当平时；不接时那一项不判
	SetServiceHours(src ServiceHourReader)

	// SetEntryComponents 接上从外面进来经过哪些组件（须在 Start 之前调用）：它们坏了、几个入口一起打不开时合成一件；不接时不按它合
	SetEntryComponents(src EntryComponentSource)

	// SubscribeImpacts 订阅被连带对象的变化（须在 Start 之前调用）：一起事件多了被连带的对象时发一次，带这起事件进行期间记下的全部
	SubscribeImpacts(fn func(IncidentAffectedUpdate))

	// IncidentImpacts 一起事件的被连带对象（与 GetIncidentDetail 的 impacts 同一份）；读不到时为空
	IncidentImpacts(ctx context.Context, incidentID string) []IncidentAffected
	// IncidentK8sEvents 一起事件进行期间记下的成员 K8s 事件（最近的在前；快照里已经没有时故障链证据与调查上下文读它）；读不到时为空
	IncidentK8sEvents(ctx context.Context, incidentID string) []IncidentK8sEvent
	// IncidentSegments 一起事件真的坏着的各段（与 GetIncidentDetail 的 Segments 同一份）；没有这起事件为空
	IncidentSegments(ctx context.Context, incidentID string) ([]IncidentSegment, error)
	// IncidentsHavingTimeline 这几起事件里，时间线上有过这一类记录的
	IncidentsHavingTimeline(ctx context.Context, incidentIDs []string, eventType string) (map[string]bool, error)
	// IncidentRecordedRecovery 事件进入恢复观察时记下的服务恢复时刻；没记下或读不到时为 nil
	IncidentRecordedRecovery(ctx context.Context, incidentID string) *RecordedRecovery

	// ActiveImpactOwners 某个集群里还在进行的事件的被连带对象：实体键 → 事件号；读不到时为空
	ActiveImpactOwners(ctx context.Context, clusterID string) map[string]string

	// SubscribeLinks 订阅拓扑归并的关联变化（须在 Start 之前调用）：受影响事件归到源头、换源头、解除（RootIncidentID 为空）。
	// Start 时会把库里恢复的有效关联逐条发一次，订阅者据此重建状态。
	// 与 SubscribeTransitions 一样只允许做不阻塞的事；同一集群内先后有序，不同集群的可能并发，订阅者自己防并发
	SubscribeLinks(fn func(IncidentLink))

	// SubscribeCoGroups 订阅「同一时刻一起出问题的一组」的组员变化（须在 Start 之前调用）：组成时每起各发一条，之后加入的各发一条。
	// Start 时会把库里没关闭的组员逐条发一次。
	// 与 SubscribeTransitions 一样只允许做不阻塞的事；检测开的与状态机开的走两条路、不同集群各走各的，可能并发，订阅者自己防并发
	SubscribeCoGroups(fn func(IncidentCoGroupMember))

	// CoGroupHold 这一起事件的自动调查等到什么时候再定：在组里不是代表的不用等（不自动调查）；代表等到窗口结束；
	// 还说不准会不会归组的等到说得准。不是检测开的、或已出了窗口的不用等
	CoGroupHold(incidentID string) CoGroupHold

	// Start 启动引擎（加载 DB 状态 + 定时 flush + Recovery 检查）。
	// 库里没关闭的事件读不出来时重试几次，仍读不出来返回 error：不带着空的状态评估（否则同一个持续的故障会另开一起）
	Start(ctx context.Context) error

	// Stop 停止引擎（最终 flush + 清理）
	Stop() error
}

// EntryComponentSource 从外面进来要经过的组件（入口路径模块满足）：集群设置里声明的，与路由挂的网关背后的工作负载
type EntryComponentSource interface {
	EntryWorkloads(ctx context.Context, clusterID string) ([]EntryWorkload, error)
}

// EntryWorkload 从外面进来要经过的一个工作负载：主体键，与哪些域名经过它（声明的是全部，网关的只有挂在它上面的）
type EntryWorkload struct {
	Key    string
	Covers func(host string) bool
}

// ProbeFailureSource 各域名最近读到的探测结果（探测模块满足）：只读已经读到的，不另查。
// maxAge 内读过时 ok = true，返回这段时间有探测结果的域名 → 连续失败次数；没读过或太旧时 ok = false
type ProbeFailureSource interface {
	RecentProbeFailures(clusterID string, maxAge time.Duration) (failures map[string]int, ok bool)
}

// ClearingSource 一起进行中的事件是不是已回落、正在等保持期：回落的时刻与保持到哪一刻（alertcond.Service 满足）
type ClearingSource interface {
	ClearingOf(clusterID, subjectKey, incidentID string) (since, confirmAt time.Time, ok bool)
}

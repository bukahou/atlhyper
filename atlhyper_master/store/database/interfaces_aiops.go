// interfaces_aiops.go AIOps 的基线、依赖图与事件的仓库与方言接口。

package database

import (
	"context"
	"database/sql"
	"time"
)

// ==================== AIOps Repository 接口 ====================

// AIOpsBaselineRepository 基线状态数据访问接口
type AIOpsBaselineRepository interface {
	BatchUpsert(ctx context.Context, states []*AIOpsBaselineState) error
	ListAll(ctx context.Context) ([]*AIOpsBaselineState, error)
	// DeleteEntities 删除某个集群里若干实体的全部基线行（实体已从集群消失）
	DeleteEntities(ctx context.Context, clusterID string, entityKeys []string) error
}

// AIOpsGraphRepository 依赖图快照数据访问接口
type AIOpsGraphRepository interface {
	Save(ctx context.Context, clusterID string, snapshot []byte) error
	Load(ctx context.Context, clusterID string) ([]byte, error)
	ListClusterIDs(ctx context.Context) ([]string, error)
}

// ==================== AIOps Incident Repository 接口 ====================

// AIOpsIncidentRepository 事件数据访问接口
type AIOpsIncidentRepository interface {
	// DeleteResolvedBefore 删除恢复时间早于 before 的事件，返回删除的事件数；未恢复的不删。
	// 有外键的子表随外键级联；没有外键的（处理人、复盘、方案与方案的步骤）在同一个事务里先删
	DeleteResolvedBefore(ctx context.Context, before time.Time) (int64, error)
	CreateIncident(ctx context.Context, inc *AIOpsIncident) error
	GetByID(ctx context.Context, id string) (*AIOpsIncident, error)
	// GetFollowing 接在这一起后面另开的那一起（恢复后稳定够久又出问题）；没有为 nil, nil
	GetFollowing(ctx context.Context, id string) (*AIOpsIncident, error)
	// SetCoGroup 把几起事件记进同一组（同一时刻一起出问题的；groupID = 代表的事件号）
	SetCoGroup(ctx context.Context, groupID string, incidentIDs []string) error
	// SetHappened 记下（覆盖）一起事件出了什么事（aiops.HappenedRecord 的 JSON）
	SetHappened(ctx context.Context, incidentID, happened string) error
	// SetBlamed 记下多出来的时间或失败花在哪一处（aiops.DependencyBlame 的 JSON）
	SetBlamed(ctx context.Context, incidentID, blamed string) error
	// SetCoGroupRule 记下一起事件按副本归组的规则（重启后放回时照它判断）
	SetCoGroupRule(ctx context.Context, incidentID, rule string) error
	// ListCoGroup 一组里的各起（含代表），按开立先后；没有这一组为空
	ListCoGroup(ctx context.Context, groupID string) ([]*AIOpsIncident, error)
	// ListForCoGroups 启动时放回归组判断要的事件：since 之后开立的，以及没关闭、在组里的
	ListForCoGroups(ctx context.Context, since time.Time) ([]*AIOpsIncident, error)
	// SetExpected 改一起计划内的中断的来源编号、名字与截止时刻；已转成正常故障的不动
	SetExpected(ctx context.Context, id, ref, label string, until time.Time) error
	// MarkExpectedOverdue 计划内的中断转成正常故障（已转过、不是计划内的不动）
	MarkExpectedOverdue(ctx context.Context, id string, at time.Time) error
	// UpdateState 只改状态；严重度是峰值，由 RaiseSeverity 单独维护
	UpdateState(ctx context.Context, id, state string) error
	// RaiseSeverity 严重度与峰值风险只升不降：传入更低的值不改动
	RaiseSeverity(ctx context.Context, id, severity string, peakRisk float64) error
	// MarkEscalated 记下首次升级到「事件中」的时刻；已有值时不覆盖
	MarkEscalated(ctx context.Context, id string, escalatedAt time.Time) error
	// SetAnomalyDuration 记下异常持续到 endedAt 为止的时长（进入恢复观察期时调用）
	SetAnomalyDuration(ctx context.Context, id string, endedAt time.Time) error
	// Resolve 关闭事件：状态置为 stable，写结束时间与关闭原因；严重度保留。
	// 时长：从恢复观察期关闭的沿用进入观察期时记下的值，其余算到关闭时刻
	Resolve(ctx context.Context, id string, resolvedAt time.Time, reason string) error
	UpdateRootCause(ctx context.Context, id, rootCause string) error
	UpdatePeakRisk(ctx context.Context, id string, peakRisk float64) error
	// RecordRecurrence 复发：复发次数加一、状态改成 state、写入一条复发时间线，同一个事务（要么都成、要么都不成）。
	// 同一起事件在 entry 的时刻已有一条同类时间线时这次复发已经写过：什么都不改，返回 ErrRecurrenceAlreadyRecorded（事件号 + 时刻是幂等键）。
	// 每一步看影响行数：事件不存在或已关闭（不被迟到的复发重开）时 ErrRecurrenceNotApplied，时间线没写上时 ErrRecurrenceTimelineNotWritten，都整笔回滚
	RecordRecurrence(ctx context.Context, id, state string, entry *AIOpsIncidentTimeline) error
	List(ctx context.Context, opts AIOpsIncidentQueryOpts) ([]*AIOpsIncident, error)
	Count(ctx context.Context, opts AIOpsIncidentQueryOpts) (int, error)
	AddEntity(ctx context.Context, entity *AIOpsIncidentEntity) error
	GetEntities(ctx context.Context, incidentID string) ([]*AIOpsIncidentEntity, error)
	AddTimeline(ctx context.Context, entry *AIOpsIncidentTimeline) error
	GetTimeline(ctx context.Context, incidentID string) ([]*AIOpsIncidentTimeline, error)
	// UpsertSignal 累计一条信号记录：首次插入，之后更新最近时刻、次数 +1、最高分取大、原文换成最新
	UpsertSignal(ctx context.Context, signal *AIOpsIncidentSignal) error
	// GetSignals 某个事件的全部信号记录
	GetSignals(ctx context.Context, incidentID string) ([]*AIOpsIncidentSignal, error)
	// SignalsOf 几起事件的全部信号记录（事件号 → 同 GetSignals 的次序），一次读完
	SignalsOf(ctx context.Context, incidentIDs []string) (map[string][]*AIOpsIncidentSignal, error)
	// HavingTimeline 这几起事件里，时间线上有过这一类记录的
	HavingTimeline(ctx context.Context, incidentIDs []string, eventType string) (map[string]bool, error)
	// SaveLink 写入或更新一条关联（以受影响事件为键，换源头时覆盖；会清掉解除时刻）
	SaveLink(ctx context.Context, link *AIOpsIncidentLink) error
	// UnlinkIncident 解除受影响事件的关联（写解除时刻）；没有有效关联时不报错
	UnlinkIncident(ctx context.Context, incidentID string, at time.Time) error
	// ListActiveLinks 某个集群当前有效的关联；clusterID 为空 = 全部集群
	ListActiveLinks(ctx context.Context, clusterID string) ([]*AIOpsIncidentLink, error)
	// ListEverLinks 某个集群曾经有过的关联（含已解除的）：归并过的事件一直算在源头下（列表、计数、详情）
	ListEverLinks(ctx context.Context, clusterID string) ([]*AIOpsIncidentLink, error)
	// UpsertImpact 记一个被连带的对象：没有就插入；有就最近时刻、失败次数、峰值错误率各取大，首次与经哪条路不变。
	// 这起事件已有 limit 个对象时新的不插入（已有的照常更新），stored 为假
	UpsertImpact(ctx context.Context, impact *AIOpsIncidentImpact, limit int) (stored bool, err error)
	// MarkImpactChecked 记下这起事件进行期间这一类证据取到过（已记过的不变）
	MarkImpactChecked(ctx context.Context, incidentID, source string, at time.Time) error
	// ListImpacts 一起事件的被连带对象（按首次先后）
	ListImpacts(ctx context.Context, incidentID string) ([]*AIOpsIncidentImpact, error)
	// ListImpactChecks 一起事件进行期间取到过的证据类别
	ListImpactChecks(ctx context.Context, incidentID string) ([]string, error)
	// ListActiveImpacts 某个集群里还在进行（警告 / 事件中）的事件的被连带对象
	ListActiveImpacts(ctx context.Context, clusterID string) ([]*AIOpsIncidentImpact, error)
	// UpsertK8sEvent 记一条事件成员的 K8s 事件（按对象、原因、消息类别去重）：没有就插入；有就首次取早、最近与次数取大。
	// 这起事件已有 limit 行时新的不插入（已有的照常更新）
	UpsertK8sEvent(ctx context.Context, event *AIOpsIncidentK8sEvent, limit int) error
	// ListK8sEvents 一起事件记下的 K8s 事件（按最近一次倒序）
	ListK8sEvents(ctx context.Context, incidentID string) ([]*AIOpsIncidentK8sEvent, error)
	// SetRecovery 记下（覆盖）一起事件的服务恢复时刻；DeleteRecovery 删掉（没有时不报错）
	SetRecovery(ctx context.Context, rec *AIOpsIncidentRecovery) error
	DeleteRecovery(ctx context.Context, incidentID string) error
	// GetRecovery 一起事件记下的服务恢复时刻；没记下时 found = false
	GetRecovery(ctx context.Context, incidentID string) (rec *AIOpsIncidentRecovery, found bool, err error)
	GetIncidentStats(ctx context.Context, clusterID string, since time.Time) (*AIOpsIncidentStatsRaw, error)
	TopRootCauses(ctx context.Context, clusterID string, since time.Time, limit int) ([]AIOpsRootCauseCount, error)
	// ListByEntity 某个集群里与指定实体相关的事件：主体是它，或成员实体里有它（键只在集群内唯一）
	// entityKeys 同一个实体的几种写法（服务实体键带环境时加上去掉环境的旧键），任一个对上就算
	ListByEntity(ctx context.Context, clusterID string, entityKeys []string, since time.Time) ([]*AIOpsIncident, error)
}

// ==================== AIOps Dialect 接口 ====================

// AIOpsBaselineDialect 基线 SQL 方言
type AIOpsBaselineDialect interface {
	Upsert(state *AIOpsBaselineState) (query string, args []any)
	SelectAll() (query string, args []any)
	DeleteEntity(clusterID, entityKey string) (query string, args []any)
	ScanRow(rows *sql.Rows) (*AIOpsBaselineState, error)
}

// AIOpsGraphDialect 依赖图 SQL 方言
type AIOpsGraphDialect interface {
	Upsert(clusterID string, snapshot []byte) (query string, args []any)
	SelectByCluster(clusterID string) (query string, args []any)
	SelectAllClusterIDs() (query string, args []any)
	ScanSnapshot(rows *sql.Rows) (clusterID string, data []byte, err error)
}

// ==================== AIOps Incident Dialect 接口 ====================

// AIOpsIncidentDialect 事件 SQL 方言
type AIOpsIncidentDialect interface {
	DeleteResolvedBefore(before time.Time) (string, []any)
	// DeleteResolvedChildren 依次执行的几条删除（没有外键的子表），每条只有一个参数：截止时刻
	DeleteResolvedChildren() []string
	InsertIncident(inc *AIOpsIncident) (string, []any)
	SelectByID(id string) (string, []any)
	SelectFollowing(id string) (string, []any)
	SetCoGroup(groupID string, incidentIDs []string) (string, []any)
	SetHappened(incidentID, happened string) (string, []any)
	SetBlamed(incidentID, blamed string) (string, []any)
	SetCoGroupRule(incidentID, rule string) (string, []any)
	SelectCoGroup(groupID string) (string, []any)
	SelectForCoGroups(since time.Time) (string, []any)
	SetExpected(id, ref, label string, until time.Time) (string, []any)
	MarkExpectedOverdue(id string, at time.Time) (string, []any)
	UpdateState(id, state string) (string, []any)
	RaiseSeverity(id, severity string, peakRisk float64) (string, []any)
	MarkEscalated(id string, escalatedAt time.Time) (string, []any)
	SetAnomalyDuration(id string, endedAt time.Time) (string, []any)
	Resolve(id string, resolvedAt time.Time, reason string) (string, []any)
	UpdateRootCause(id, rootCause string) (string, []any)
	UpdatePeakRisk(id string, peakRisk float64) (string, []any)
	// Recur 还没关闭、这一时刻（秒）还没有 eventType 类时间线的事件复发：次数加一、状态改成 state（一条语句）；
	// 不存在、已关闭或这次复发已写过时影响 0 行
	Recur(id, state, eventType string, at time.Time) (string, []any)
	// CountTimelineAt 这起事件在 at 这一时刻（秒）有几条 eventType 类的时间线
	CountTimelineAt(incidentID, eventType string, at time.Time) (string, []any)
	// SelectIncidents 按条件列出；CountIncidents 同样的条件（次序、Limit、Offset 除外）有几起
	SelectIncidents(opts AIOpsIncidentQueryOpts) (string, []any)
	CountIncidents(opts AIOpsIncidentQueryOpts) (string, []any)
	// SelectIncidentsByEntity 主体是其中一个键，或成员实体里有其中一个键；entityKeys 至少一个
	SelectIncidentsByEntity(clusterID string, entityKeys []string, since time.Time) (string, []any)
	// CountSince 到 SelectTopSubjects 是 since 起开始的事件的统计，计划内的中断（转成正常故障的除外）都不算
	CountSince(clusterID string, since time.Time) (string, []any)
	// CountActiveSince 仍在异常中的（警告 / 事件中）；恢复观察中的问题已经消失，不算
	CountActiveSince(clusterID string, since time.Time) (string, []any)
	// AverageDurationSince 已解决的平均时长（秒），一起都没有时是 NULL；失联关闭的（stale）、人认作新的平时的（new_usual）不算恢复，与 aiops.RecoveryOf 同一判断
	AverageDurationSince(clusterID string, since time.Time) (string, []any)
	CountRecurringSince(clusterID string, since time.Time) (string, []any)
	// CountBySeveritySince、CountByStateSince 每行一个严重度（状态）与它的起数
	CountBySeveritySince(clusterID string, since time.Time) (string, []any)
	CountByStateSince(clusterID string, since time.Time) (string, []any)
	// SelectTopSubjects 每行一个主体与它的起数，多的在前
	SelectTopSubjects(clusterID string, since time.Time, limit int) (string, []any)
	InsertEntity(entity *AIOpsIncidentEntity) (string, []any)
	SelectEntities(incidentID string) (string, []any)
	InsertTimeline(entry *AIOpsIncidentTimeline) (string, []any)
	SelectTimeline(incidentID string) (string, []any)
	// SelectHavingTimeline 这几起里，时间线上有过这一类记录的事件号（不重复）
	SelectHavingTimeline(eventType string, incidentIDs ...string) (string, []any)
	UpsertSignal(signal *AIOpsIncidentSignal) (string, []any)
	SelectSignals(incidentIDs ...string) (string, []any)
	ScanSignal(rows *sql.Rows) (*AIOpsIncidentSignal, error)
	SaveLink(link *AIOpsIncidentLink) (string, []any)
	UnlinkIncident(incidentID string, at time.Time) (string, []any)
	SelectActiveLinks(clusterID string) (string, []any)
	SelectEverLinks(clusterID string) (string, []any)
	ScanLink(rows *sql.Rows) (*AIOpsIncidentLink, error)
	UpsertImpact(impact *AIOpsIncidentImpact, limit int) (string, []any)
	MarkImpactChecked(incidentID, source string, at time.Time) (string, []any)
	SelectImpacts(incidentID string) (string, []any)
	SelectImpactChecks(incidentID string) (string, []any)
	SelectActiveImpacts(clusterID string) (string, []any)
	ScanImpact(rows *sql.Rows) (*AIOpsIncidentImpact, error)
	UpsertK8sEvent(event *AIOpsIncidentK8sEvent, limit int) (string, []any)
	SelectK8sEvents(incidentID string) (string, []any)
	ScanK8sEvent(rows *sql.Rows) (*AIOpsIncidentK8sEvent, error)
	UpsertRecovery(rec *AIOpsIncidentRecovery) (string, []any)
	DeleteRecovery(incidentID string) (string, []any)
	SelectRecovery(incidentID string) (string, []any)
	// IncidentColumns 事件表的列清单（逗号分隔），顺序与 ScanIncident 一致；prefix 为表别名（如 "i."），可为空
	IncidentColumns(prefix string) string
	ScanIncident(rows *sql.Rows) (*AIOpsIncident, error)
	ScanEntity(rows *sql.Rows) (*AIOpsIncidentEntity, error)
	ScanTimeline(rows *sql.Rows) (*AIOpsIncidentTimeline, error)
}

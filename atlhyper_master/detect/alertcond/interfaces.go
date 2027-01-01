// Package alertcond 告警条件（A5）：用户定的线。每 30 秒用快照里的当前值判一次，过线并持续够久就开立一起事件，
// 之后经引擎与系统发现的事件走同一条路（落库、故障链、自动调查、通知、认领）。
//
// 一条条件同时只对应一起没关闭的事件：过线 → 开立并升级；回到线内持续 5 分钟 → 恢复观察；
// 观察期内再过线 → 复发；观察期满 → 关闭。条件被停用或删除时按「回到线内」处理。
// Master 重启后，从库里没关闭的条件事件接着管（引擎的状态机不接手它们）。
package alertcond

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

// Conditions 告警条件的对外入口（网关只认它）
type Conditions interface {
	// List 某个集群的条件，带「现在」一列与这条条件开立、还没关闭的事件
	List(ctx context.Context, clusterID string) (*model.ConditionList, error)
	Create(ctx context.Context, in model.ConditionInput, actor string) (*model.AlertCondition, error)
	Update(ctx context.Context, id string, in model.ConditionInput) (*model.AlertCondition, error)
	Delete(ctx context.Context, id string) error
	// Name 条件的名字（事件详情写「来自哪条条件」）；没有这条时返回 false
	Name(ctx context.Context, id string) (string, bool)
	// ClusterOf 条件属于哪个集群（删除时交给审计）；没有这条时返回 false
	ClusterOf(ctx context.Context, id string) (string, bool)
	// Preview 照这条条件（不保存）回放过去 7 天会触发几次
	Preview(ctx context.Context, in model.ConditionInput) (*model.ConditionPreview, error)
}

// IncidentSink 事件落库并发给订阅者、读没关闭的事件（aiops.Engine 满足）
type IncidentSink interface {
	RecordExternalTransition(ctx context.Context, transition aiops.IncidentTransition, risk *aiops.SubjectRisk)
	GetIncidents(ctx context.Context, opts aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error)
	// OpenIncidents 没关闭的事件（启动时接着管用）；读失败返回 error，不当成「没有」
	OpenIncidents(ctx context.Context) ([]*aiops.Incident, error)
	// IncidentRecoveryStartedAt 事件最近一次进入恢复观察的时刻（重启后判同一起还是另开一起用）；ok = false 不知道
	IncidentRecoveryStartedAt(ctx context.Context, incidentID string) (time.Time, bool)
}

// EntryVerdicts 对外入口后面的服务怎么样（aiops 引擎满足）。sink 同时满足它时，应该打不开的、碰巧连着失败几次的不开事件
type EntryVerdicts interface {
	// EntryEmptied 后面的服务全被人缩到了 0
	EntryEmptied(clusterID, ingressKey string) bool
	// EntryFailuresByChance 后面的服务有人认下过错误率的，碰巧连着失败几次还不算稀奇；没认过为 0
	EntryFailuresByChance(clusterID, ingressKey string) int
}

// ProbeReader 从外面探测（S1）：各域名的最新状态（每轮判断）与分桶结果（回放）；probes.Service 满足，自带短缓存
type ProbeReader interface {
	ProbeStatuses(ctx context.Context, clusterID string) ([]model.ProbeHostStatus, error)
	ProbeSeriesSince(ctx context.Context, clusterID, host string, since, bucket time.Duration) (*model.ProbeSeries, error)
}

// ErrorCounter 一种错误（S4 的指纹）的次数：最近一段（每轮判断）与按格的历史（回放）；errorgroups.Service 满足
type ErrorCounter interface {
	// RecentErrorCount 数不了（刚启动、刷新停了、没有这一种）时 ok = false
	RecentErrorCount(ctx context.Context, clusterID, fingerprint string, window time.Duration) (model.ErrorRecentCount, bool, error)
	// ErrorCountSeries 没有这一种时返回 model.ErrErrorGroupNotFound
	ErrorCountSeries(ctx context.Context, clusterID, fingerprint string, from, to time.Time, step time.Duration) (*model.ErrorCountSeries, error)
}

// SnapshotReader 集群快照
type SnapshotReader interface {
	GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error)
}

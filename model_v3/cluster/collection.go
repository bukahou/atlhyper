package cluster

import (
	"slices"
	"time"
)

// 其余各类在 StaleKinds 里的名字（与 Agent 采集器的类别名一致；Pod、三类工作负载、ReplicaSet 见 workload_collected.go，HPA 见 autoscaler.go）
const (
	StaleKindNodes                  = "nodes"
	StaleKindJobs                   = "jobs"
	StaleKindCronJobs               = "cronjobs"
	StaleKindServices               = "services"
	StaleKindIngresses              = "ingresses"
	StaleKindHTTPRoutes             = "httproutes"
	StaleKindGateways               = "gateways"
	StaleKindNetworkPolicies        = "networkpolicies"
	StaleKindPersistentVolumes      = "persistentvolumes"
	StaleKindPersistentVolumeClaims = "persistentvolumeclaims"
	StaleKindConfigMaps             = "configmaps"
	StaleKindSecrets                = "secrets"
	StaleKindServiceAccounts        = "serviceaccounts"
	StaleKindResourceQuotas         = "resourcequotas"
	StaleKindLimitRanges            = "limitranges"
	StaleKindNamespaces             = "namespaces"
	StaleKindEvents                 = "events"
	StaleKindRoutes                 = "routes"
	StaleKindArgoApps               = "argoapps"
)

// 一类资源在一份快照里的采集情况（KindCollection.State）
const (
	// CollectionCollected 这一轮采到：列表就是现状，空 = 集群里没有
	CollectionCollected = "collected"
	// CollectionReused 这一轮没采到，列表是上次采到的（LastSuccessAt）
	CollectionReused = "reused"
	// CollectionNotCollected 这一轮没采到，也没有可沿用的：列表为空不代表集群里没有
	CollectionNotCollected = "not_collected"
)

// 没采到 / 沿用的原因（KindCollection.Reason）；Agent 不报失败原因，这里只有 Master 自己判得出的几种，其余为空
const (
	// CollectionReasonNoPermission Agent 没有读这一类的权限
	CollectionReasonNoPermission = "no_permission"
	// CollectionReasonAgentSilent 整份快照超过 SnapshotStaleAfter 没更新：Agent 停推或连不上
	CollectionReasonAgentSilent = "agent_silent"
	// CollectionReasonNotReported 这个 Agent 不报这一类（旧版本，或这一类的采集没接上）
	CollectionReasonNotReported = "not_reported"
)

// KindCollection 一类资源在一份快照里的采集情况
type KindCollection struct {
	State string
	// LastSuccessAt 这一类最后一次采到的时刻：采到 = 取快照的时刻；不知道或从没采到过为零值
	LastSuccessAt time.Time
	// Reason 原因代码（CollectionReason*）；不知道为空
	Reason string
}

// CollectionOf 一类资源（staleKind 是采集器的类别名）在这份快照里到 now 为止的采集情况。
// 资源列表、各类个数、交给模型的清单都按它判，与方案观察用的 collected / StaleAt 同一份数据：
//   - StaleKinds 里有这一类：沿用（Agent 用上一轮的顶上）或没采到（连续失败太久已留空 / 从没采到过）
//   - Gateway 没有读权限（GatewaysNotCollected）、HPA 这一项 Agent 根本没带（nil）：没采到
//   - 整份快照太旧（Agent 停推）：采到的也只能算沿用，上次 = 取快照的时刻
//
// 不带 staleKinds 的旧版 Agent 只能按采到算（与 collected 一致）
func (s *ClusterSnapshot) CollectionOf(staleKind string, now time.Time) KindCollection {
	c := KindCollection{State: CollectionCollected, LastSuccessAt: s.FetchedAt}
	if i := slices.IndexFunc(s.StaleKinds, func(k StaleKind) bool { return k.Kind == staleKind }); i >= 0 {
		k := s.StaleKinds[i]
		c.LastSuccessAt = k.LastSuccessAt
		c.State = CollectionReused
		if k.Unavailable {
			c.State = CollectionNotCollected
		}
	}
	switch {
	case staleKind == StaleKindGateways && s.GatewaysNotCollected:
		// 没权限不算失败、不进 StaleKinds；沿用的也是「没权限」，什么时候有过数据不知道
		c = KindCollection{State: CollectionNotCollected, Reason: CollectionReasonNoPermission}
	case staleKind == StaleKindHPAs && s.HPAs == nil && c.State == CollectionCollected:
		// 只看 Agent 没带这一项的：采集失败已留空的也是 nil，那是上面的「没采到」
		c = KindCollection{State: CollectionNotCollected, Reason: CollectionReasonNotReported}
	}
	if s.StaleAt(now) {
		if c.State == CollectionCollected {
			c.State = CollectionReused
		}
		if c.Reason == "" {
			c.Reason = CollectionReasonAgentSilent
		}
	}
	return c
}

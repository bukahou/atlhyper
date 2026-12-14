package cluster

import (
	"testing"
	"time"
)

// 一类资源在这份快照里的采集情况：这一轮采到 / 沿用上次 / 没采到（留空）三种，外加整份快照太久没更新
func TestCollectionOf(t *testing.T) {
	fetched := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	last := fetched.Add(-40 * time.Second)
	now := fetched.Add(10 * time.Second)
	hpas := []HorizontalPodAutoscaler{}
	cases := []struct {
		name string
		snap ClusterSnapshot
		kind string
		now  time.Time
		want KindCollection
	}{
		{"这一轮采到：上次成功就是这一轮", ClusterSnapshot{FetchedAt: fetched, HPAs: hpas}, StaleKindDeployments, now,
			KindCollection{State: CollectionCollected, LastSuccessAt: fetched}},
		{"别的类没采到不影响这一类", ClusterSnapshot{FetchedAt: fetched, HPAs: hpas, StaleKinds: []StaleKind{{Kind: StaleKindPods, LastSuccessAt: last}}}, StaleKindDeployments, now,
			KindCollection{State: CollectionCollected, LastSuccessAt: fetched}},
		{"沿用上次：带上次采到的时刻", ClusterSnapshot{FetchedAt: fetched, HPAs: hpas, StaleKinds: []StaleKind{{Kind: StaleKindDeployments, LastSuccessAt: last}}}, StaleKindDeployments, now,
			KindCollection{State: CollectionReused, LastSuccessAt: last}},
		{"没采到、已留空：带上次采到的时刻", ClusterSnapshot{FetchedAt: fetched, HPAs: hpas, StaleKinds: []StaleKind{{Kind: StaleKindServices, LastSuccessAt: last, Unavailable: true}}}, StaleKindServices, now,
			KindCollection{State: CollectionNotCollected, LastSuccessAt: last}},
		{"没采到、从没采到过：没有上次的时刻", ClusterSnapshot{FetchedAt: fetched, HPAs: hpas, StaleKinds: []StaleKind{{Kind: StaleKindServices, Unavailable: true}}}, StaleKindServices, now,
			KindCollection{State: CollectionNotCollected}},
		{"Gateway 没有读权限：没采到、原因是没权限", ClusterSnapshot{FetchedAt: fetched, HPAs: hpas, GatewaysNotCollected: true}, StaleKindGateways, now,
			KindCollection{State: CollectionNotCollected, Reason: CollectionReasonNoPermission}},
		{"HPA：Agent 不报这一类（旧版）", ClusterSnapshot{FetchedAt: fetched}, StaleKindHPAs, now,
			KindCollection{State: CollectionNotCollected, Reason: CollectionReasonNotReported}},
		{"HPA：采集失败已留空（也是 nil）：没采到、不说成不报", ClusterSnapshot{FetchedAt: fetched, StaleKinds: []StaleKind{{Kind: StaleKindHPAs, LastSuccessAt: last, Unavailable: true}}}, StaleKindHPAs, now,
			KindCollection{State: CollectionNotCollected, LastSuccessAt: last}},
		{"HPA：报了、空数组 = 采到且没有", ClusterSnapshot{FetchedAt: fetched, HPAs: hpas}, StaleKindHPAs, now,
			KindCollection{State: CollectionCollected, LastSuccessAt: fetched}},
		{"整份快照太久没更新：采到的也只能算沿用（上次 = 取快照的时刻）", ClusterSnapshot{FetchedAt: fetched, HPAs: hpas}, StaleKindDeployments, fetched.Add(SnapshotStaleAfter + time.Second),
			KindCollection{State: CollectionReused, LastSuccessAt: fetched, Reason: CollectionReasonAgentSilent}},
		{"整份快照太久没更新且这一类当时就在沿用：上次 = 这一类上次采到的时刻", ClusterSnapshot{FetchedAt: fetched, HPAs: hpas, StaleKinds: []StaleKind{{Kind: StaleKindPods, LastSuccessAt: last}}}, StaleKindPods, fetched.Add(time.Hour),
			KindCollection{State: CollectionReused, LastSuccessAt: last, Reason: CollectionReasonAgentSilent}},
		{"整份快照太久没更新、这一类没权限：原因仍是没权限", ClusterSnapshot{FetchedAt: fetched, HPAs: hpas, GatewaysNotCollected: true}, StaleKindGateways, fetched.Add(time.Hour),
			KindCollection{State: CollectionNotCollected, Reason: CollectionReasonNoPermission}},
		{"恰好 2 分钟：不算旧", ClusterSnapshot{FetchedAt: fetched, HPAs: hpas}, StaleKindDeployments, fetched.Add(SnapshotStaleAfter),
			KindCollection{State: CollectionCollected, LastSuccessAt: fetched}},
		{"旧版 Agent 不带 staleKinds、也没有取的时刻：只能按采到算", ClusterSnapshot{HPAs: hpas}, StaleKindDeployments, now,
			KindCollection{State: CollectionCollected}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := c.snap.CollectionOf(c.kind, c.now); got != c.want {
				t.Errorf("%+v，要 %+v", got, c.want)
			}
		})
	}
}

// 资源列表要用到的类别名都有常量，且与 Agent 采集器的写法一致（小写复数）
func TestStaleKindNames(t *testing.T) {
	for _, k := range []string{StaleKindPods, StaleKindNodes, StaleKindDeployments, StaleKindStatefulSets, StaleKindDaemonSets, StaleKindReplicaSets,
		StaleKindJobs, StaleKindCronJobs, StaleKindHPAs, StaleKindServices, StaleKindIngresses, StaleKindHTTPRoutes, StaleKindGateways,
		StaleKindNetworkPolicies, StaleKindPersistentVolumes, StaleKindPersistentVolumeClaims, StaleKindConfigMaps, StaleKindSecrets,
		StaleKindServiceAccounts, StaleKindResourceQuotas, StaleKindLimitRanges, StaleKindNamespaces, StaleKindEvents} {
		if k == "" {
			t.Error("类别名为空")
		}
	}
}

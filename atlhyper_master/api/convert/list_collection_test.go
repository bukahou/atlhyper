package convert

import (
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/model_v3/cluster"
)

// 资源列表的采集情况：三种状态各自的形状（时间是 UTC RFC 3339、秒；不知道的是 null）
func TestListCollection(t *testing.T) {
	tokyo := time.FixedZone("JST", 9*3600)
	fetched := time.Date(2026, 1, 2, 12, 4, 5, 600_000_000, tokyo)
	last := fetched.Add(-40 * time.Second)
	now := fetched.Add(10 * time.Second)
	cases := []struct {
		name string
		snap cluster.ClusterSnapshot
		kind string
		now  time.Time
		want string
	}{
		{"这一轮采到、有对象", cluster.ClusterSnapshot{FetchedAt: fetched, Deployments: make([]cluster.Deployment, 2)}, cluster.StaleKindDeployments, now,
			`{"state":"collected","lastSuccessAt":"2026-01-02T03:04:05Z","reason":null}`},
		{"这一轮采到、没有对象：仍是采到", cluster.ClusterSnapshot{FetchedAt: fetched}, cluster.StaleKindDeployments, now,
			`{"state":"collected","lastSuccessAt":"2026-01-02T03:04:05Z","reason":null}`},
		{"沿用上次", cluster.ClusterSnapshot{FetchedAt: fetched, StaleKinds: []cluster.StaleKind{{Kind: cluster.StaleKindDeployments, LastSuccessAt: last}}}, cluster.StaleKindDeployments, now,
			`{"state":"reused","lastSuccessAt":"2026-01-02T03:03:25Z","reason":null}`},
		{"没采到、从没采到过", cluster.ClusterSnapshot{FetchedAt: fetched, StaleKinds: []cluster.StaleKind{{Kind: cluster.StaleKindDeployments, Unavailable: true}}}, cluster.StaleKindDeployments, now,
			`{"state":"not_collected","lastSuccessAt":null,"reason":null}`},
		{"没采到、没权限", cluster.ClusterSnapshot{FetchedAt: fetched, GatewaysNotCollected: true}, cluster.StaleKindGateways, now,
			`{"state":"not_collected","lastSuccessAt":null,"reason":"no_permission"}`},
		{"Agent 太久没上报", cluster.ClusterSnapshot{FetchedAt: fetched}, cluster.StaleKindDeployments, fetched.Add(5 * time.Minute),
			`{"state":"reused","lastSuccessAt":"2026-01-02T03:04:05Z","reason":"agent_silent"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, _ := json.Marshal(ListCollectionOf(&c.snap, c.kind, c.now))
			if string(got) != c.want {
				t.Errorf("%s\n要 %s", got, c.want)
			}
		})
	}
}

// 命名空间抽屉里列的每一类都认得出采集器类别（认不出时只会一直算「采到」）
func TestStaleKindOf_NamespaceKinds(t *testing.T) {
	for _, k := range namespaceKinds {
		if StaleKindOf(k) == "" {
			t.Errorf("%s 没有采集器类别", k)
		}
	}
	if StaleKindOf("nosuchkind") != "" {
		t.Error("不认识的类型应为空串")
	}
}

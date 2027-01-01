package k8s

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	resourcesquery "AtlHyper/atlhyper_master/api/query/resources"
	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/intake/datahub/memory"
	"AtlHyper/model/cluster"
)

type listWithCollection struct {
	Data       []json.RawMessage `json:"data"`
	Total      int               `json:"total"`
	Collection struct {
		State         string  `json:"state"`
		LastSuccessAt *string `json:"lastSuccessAt"`
		Reason        *string `json:"reason"`
	} `json:"collection"`
}

func decodeList(t *testing.T, h http.HandlerFunc, path string) listWithCollection {
	t.Helper()
	var got listWithCollection
	if err := json.Unmarshal(listBody(t, h, path), &got); err != nil {
		t.Fatalf("%s：%v", path, err)
	}
	return got
}

// 快照里这一类这一轮没采到（连续失败已留空）：列表为空，但说的是「没采到」，带上次采到的时刻；不是「采到、0 个」
func TestK8sLists_NotCollectedKind(t *testing.T) {
	fetched := time.Now().UTC().Truncate(time.Second)
	last := fetched.Add(-3 * time.Minute)
	for _, k := range listKinds {
		snap := &cluster.ClusterSnapshot{FetchedAt: fetched, HPAs: []cluster.HorizontalPodAutoscaler{},
			StaleKinds: []cluster.StaleKind{{Kind: k.staleKind, LastSuccessAt: last, Unavailable: true}}}
		got := decodeList(t, listOf(listStub{snap: snap}, k.staleKind), k.path)
		if got.Collection.State != "not_collected" || got.Collection.LastSuccessAt == nil || *got.Collection.LastSuccessAt != last.Format(time.RFC3339) {
			t.Errorf("%s：%+v", k.path, got.Collection)
		}
		if len(got.Data) != 0 || got.Total != 0 {
			t.Errorf("%s：没采到时列表应为空，%d 项", k.path, len(got.Data))
		}
	}
}

// 这一类沿用上一轮：状态是沿用，带上次采到的时刻
func TestK8sLists_ReusedKind(t *testing.T) {
	fetched := time.Now().UTC().Truncate(time.Second)
	last := fetched.Add(-30 * time.Second)
	for _, k := range listKinds {
		snap := &cluster.ClusterSnapshot{FetchedAt: fetched, HPAs: []cluster.HorizontalPodAutoscaler{},
			StaleKinds: []cluster.StaleKind{{Kind: k.staleKind, LastSuccessAt: last}}}
		got := decodeList(t, listOf(listStub{snap: snap}, k.staleKind), k.path)
		if got.Collection.State != "reused" || got.Collection.LastSuccessAt == nil || *got.Collection.LastSuccessAt != last.Format(time.RFC3339) {
			t.Errorf("%s：%+v", k.path, got.Collection)
		}
	}
}

// 阳性对照：这一轮采到且为空 → 仍是「采到、0 个」；别的类没采到不影响这一类；上次成功 = 取快照的时刻
func TestK8sLists_CollectedEmptyStaysCollected(t *testing.T) {
	fetched := time.Now().UTC().Truncate(time.Second)
	for _, k := range listKinds {
		other := cluster.StaleKindEvents
		snap := &cluster.ClusterSnapshot{FetchedAt: fetched, HPAs: []cluster.HorizontalPodAutoscaler{},
			StaleKinds: []cluster.StaleKind{{Kind: other, Unavailable: true}}}
		got := decodeList(t, listOf(listStub{snap: snap}, k.staleKind), k.path)
		if got.Collection.State != "collected" || got.Total != 0 || got.Collection.Reason != nil ||
			got.Collection.LastSuccessAt == nil || *got.Collection.LastSuccessAt != fetched.Format(time.RFC3339) {
			t.Errorf("%s：%+v total=%d", k.path, got.Collection, got.Total)
		}
	}
}

// 阳性对照：这一轮采到、有对象 → 「采到」
func TestK8sLists_CollectedWithItems(t *testing.T) {
	stub := listStub{snap: &cluster.ClusterSnapshot{FetchedAt: time.Now(), Deployments: make([]cluster.Deployment, 2)}}
	got := decodeList(t, ListHandler(stub, cluster.StaleKindDeployments), "/api/v2/deployments")
	if got.Collection.State != "collected" || got.Total != 2 {
		t.Errorf("%+v total=%d", got.Collection, got.Total)
	}
}

// Gateway 没有读权限：没采到、原因是没权限（原来另带的 notCollected 并进同一个结构）
func TestGatewayList_NoPermission(t *testing.T) {
	stub := listStub{snap: &cluster.ClusterSnapshot{FetchedAt: time.Now(), GatewaysNotCollected: true}}
	got := decodeList(t, ListHandler(stub, cluster.StaleKindGateways), "/api/v2/gateways")
	if got.Collection.State != "not_collected" || got.Collection.Reason == nil || *got.Collection.Reason != "no_permission" {
		t.Errorf("%+v", got.Collection)
	}
}

// storeQuery 真的内存仓库 + 真的 K8s 查询：Deployment 列表从 Agent 上报的快照一路到接口响应
type storeQuery struct {
	service.Query
	k8s *resourcesquery.K8sQuery
}

func (s storeQuery) GetSnapshot(ctx context.Context, clusterID string) (*cluster.ClusterSnapshot, error) {
	return s.k8s.GetSnapshot(ctx, clusterID)
}
func (storeQuery) LatestChangeAt(context.Context, string, string) (map[string]time.Time, error) {
	return map[string]time.Time{}, nil
}

// Agent 上报的快照里 Deployment 这一轮没采到 → 存进仓库 → 列表接口：沿用的照常给出、标沿用；留空的标没采到（不是「采到、0 个」）；
// 下一轮采到了就回到「采到」
func TestDeploymentList_FromStoredSnapshot(t *testing.T) {
	store := memory.NewMemoryStore(time.Minute, time.Hour)
	q := storeQuery{k8s: resourcesquery.NewK8sQuery(store)}
	now := time.Now().UTC().Truncate(time.Second)
	last := now.Add(-20 * time.Second)
	deploy := cluster.Deployment{Summary: cluster.DeploymentSummary{Name: "web", Namespace: "default"}}
	steps := []struct {
		name  string
		snap  cluster.ClusterSnapshot
		state string
		total int
	}{
		{"沿用上一轮", cluster.ClusterSnapshot{ClusterID: "c1", FetchedAt: now, Deployments: []cluster.Deployment{deploy},
			StaleKinds: []cluster.StaleKind{{Kind: cluster.StaleKindDeployments, LastSuccessAt: last}}}, "reused", 1},
		{"沿用到上限后留空", cluster.ClusterSnapshot{ClusterID: "c1", FetchedAt: now,
			StaleKinds: []cluster.StaleKind{{Kind: cluster.StaleKindDeployments, LastSuccessAt: last, Unavailable: true}}}, "not_collected", 0},
		{"这一轮采到、没有对象", cluster.ClusterSnapshot{ClusterID: "c1", FetchedAt: now, Deployments: []cluster.Deployment{}}, "collected", 0},
		{"这一轮采到、有对象", cluster.ClusterSnapshot{ClusterID: "c1", FetchedAt: now, Deployments: []cluster.Deployment{deploy}}, "collected", 1},
	}
	for _, s := range steps {
		snap := s.snap
		if err := store.SetSnapshot("c1", &snap); err != nil {
			t.Fatal(err)
		}
		got := decodeList(t, ListHandler(q, cluster.StaleKindDeployments), "/api/v2/deployments")
		if got.Collection.State != s.state || got.Total != s.total {
			t.Errorf("%s：%s，%d 个；要 %s，%d 个", s.name, got.Collection.State, got.Total, s.state, s.total)
		}
	}
}

// 命名空间清单的 Pod 个数是从 Pod 这一类数的：清单带 Pod 这一类的采集情况（countCollection.pods），没采到时页面不把 0 当成没有 Pod
func TestNamespaceList_PodCountCollection(t *testing.T) {
	fetched := time.Now().UTC().Truncate(time.Second)
	last := fetched.Add(-2 * time.Minute)
	type body struct {
		Collection      struct{ State string } `json:"collection"`
		CountCollection struct {
			Pods struct {
				State         string  `json:"state"`
				LastSuccessAt *string `json:"lastSuccessAt"`
			} `json:"pods"`
		} `json:"countCollection"`
	}
	cases := []struct {
		name, pods, namespaces string
		stale                  []cluster.StaleKind
	}{
		{"Pod 没采到", "not_collected", "collected", []cluster.StaleKind{{Kind: cluster.StaleKindPods, LastSuccessAt: last, Unavailable: true}}},
		{"Pod 沿用上次", "reused", "collected", []cluster.StaleKind{{Kind: cluster.StaleKindPods, LastSuccessAt: last}}},
		{"阳性对照：都采到", "collected", "collected", nil},
		{"命名空间没采到不影响 Pod 个数的状态", "collected", "not_collected", []cluster.StaleKind{{Kind: cluster.StaleKindNamespaces, Unavailable: true}}},
	}
	for _, c := range cases {
		stub := listStub{snap: &cluster.ClusterSnapshot{FetchedAt: fetched, StaleKinds: c.stale,
			Namespaces: []cluster.Namespace{{Summary: cluster.NamespaceSummary{Name: "shop"}}}}}
		var got body
		if err := json.Unmarshal(listBody(t, NewNamespaceHandler(stub).List, "/api/v2/namespaces"), &got); err != nil {
			t.Fatal(err)
		}
		if got.CountCollection.Pods.State != c.pods || got.Collection.State != c.namespaces {
			t.Errorf("%s：pods %s、namespaces %s", c.name, got.CountCollection.Pods.State, got.Collection.State)
		}
	}
}

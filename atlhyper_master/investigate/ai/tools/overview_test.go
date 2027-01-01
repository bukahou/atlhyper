package tools

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/investigate/ai/toolkit"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/agent"
	"AtlHyper/model_v3/cluster"
)

type fakeClusterLister struct {
	clusters []agent.ClusterInfo
	err      error
}

func (f fakeClusterLister) ListClusters(context.Context) ([]agent.ClusterInfo, error) {
	return f.clusters, f.err
}

type fakeOverviewReader struct {
	overviews map[string]*model.ClusterOverview
	err       error
}

func (f fakeOverviewReader) GetOverview(_ context.Context, clusterID string) (*model.ClusterOverview, error) {
	return f.overviews[clusterID], f.err
}

func overviewRegistry(d Deps) *toolkit.Registry {
	reg := toolkit.NewRegistry()
	reg.Register(overviewTools(d)...)
	return reg
}

func TestListClusters(t *testing.T) {
	seen := time.Date(2026, 11, 26, 4, 0, 0, 0, time.UTC)
	reg := overviewRegistry(Deps{Clusters: fakeClusterLister{clusters: []agent.ClusterInfo{
		{ClusterID: "c1", Status: "online", LastSeen: seen, NodeCount: 4, PodCount: 170, OTelAvailable: true},
	}}})
	tool, ok := reg.Lookup("list_clusters")
	if !ok {
		t.Fatal("list_clusters 没注册")
	}
	if tool.NeedsCluster() {
		t.Error("list_clusters 不针对某个集群")
	}
	if tool.Effect() != toolkit.EffectRead {
		t.Errorf("Effect = %q", tool.Effect())
	}

	// 不给集群也能调：处理函数不看 clusterID
	out, err := execTool(context.Background(), reg, "", allowAll, "list_clusters", "{}")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Clusters []agent.ClusterInfo `json:"clusters"`
		Total    int                 `json:"total"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("结果不是 JSON: %v（%s）", err, out)
	}
	if got.Total != 1 || len(got.Clusters) != 1 || got.Clusters[0].ClusterID != "c1" || !got.Clusters[0].LastSeen.Equal(seen) {
		t.Errorf("结果 = %+v", got)
	}

	// 没有集群时给空列表，不是 null
	empty := overviewRegistry(Deps{Clusters: fakeClusterLister{}})
	out, err = execTool(context.Background(), empty, "", allowAll, "list_clusters", "{}")
	if err != nil || out != `{"clusters":[],"total":0}` {
		t.Errorf("空结果 = (%s, %v)", out, err)
	}

	// 查失败是错误，不是空列表
	failing := overviewRegistry(Deps{Clusters: fakeClusterLister{err: errors.New("store down")}})
	if _, err := execTool(context.Background(), failing, "", allowAll, "list_clusters", "{}"); err == nil {
		t.Error("列出集群失败应返回错误")
	}
}

func TestGetClusterOverview(t *testing.T) {
	overview := &model.ClusterOverview{ClusterID: "c1"}
	reg := overviewRegistry(Deps{Overview: fakeOverviewReader{overviews: map[string]*model.ClusterOverview{"c1": overview}}})

	out, err := execTool(context.Background(), reg, "c1", allowAll, "get_cluster_overview", "{}")
	if err != nil {
		t.Fatal(err)
	}
	var got model.ClusterOverview
	if err := json.Unmarshal([]byte(out), &got); err != nil || got.ClusterID != "c1" {
		t.Errorf("结果 = (%s, %v)", out, err)
	}

	// 还没有数据的集群：明确报错，不返回空对象装成功
	if _, err := execTool(context.Background(), reg, "c2", allowAll, "get_cluster_overview", "{}"); !errors.Is(err, ErrNoClusterData) {
		t.Errorf("没有数据应返回 ErrNoClusterData，实际 %v", err)
	}

	failing := overviewRegistry(Deps{Overview: fakeOverviewReader{err: errors.New("store down")}})
	if _, err := execTool(context.Background(), failing, "c1", allowAll, "get_cluster_overview", "{}"); err == nil || errors.Is(err, ErrNoClusterData) {
		t.Errorf("查失败应是另一种错误，实际 %v", err)
	}
}

// 两个概览工具只要 0 级的 cluster.read，任何已识别的调用者都看得到
func TestOverviewTools_Permission(t *testing.T) {
	reg := overviewRegistry(Deps{})
	onlyClusterRead := func(p string) bool { return p == toolkit.PermClusterRead }
	for _, tool := range reg.Tools() {
		if !tool.VisibleTo(onlyClusterRead) {
			t.Errorf("有 cluster.read 应看到 %s", tool.Name())
		}
		if tool.VisibleTo(func(string) bool { return false }) {
			t.Errorf("没有 cluster.read 不应看到 %s", tool.Name())
		}
	}
	if len(reg.Tools()) != 2 {
		t.Fatalf("概览工具应有 2 个，实际 %d", len(reg.Tools()))
	}
}

// 概览里的数量各自带这一类这一轮采没采到（与资源列表同一个结构）：Pod 没采到时 Pod 数是 0 不代表没有；
// 采到的类照常是 collected；说明里告诉模型「没采到 ≠ 没有」
func TestGetClusterOverview_Collection(t *testing.T) {
	fetched := time.Now().UTC().Truncate(time.Second)
	snap := &cluster.ClusterSnapshot{FetchedAt: fetched, StaleKinds: []cluster.StaleKind{
		{Kind: cluster.StaleKindPods, LastSuccessAt: fetched.Add(-2 * time.Minute), Unavailable: true},
		{Kind: cluster.StaleKindDeployments, LastSuccessAt: fetched.Add(-20 * time.Second)},
	}}
	reg := overviewRegistry(Deps{
		Overview:  fakeOverviewReader{overviews: map[string]*model.ClusterOverview{"c1": {ClusterID: "c1"}}},
		Snapshots: fakeSnaps{snap: snap},
	})
	out, err := execTool(context.Background(), reg, "c1", allowAll, "get_cluster_overview", "{}")
	if err != nil {
		t.Fatal(err)
	}
	var got struct {
		Collection map[string]struct {
			State         string  `json:"state"`
			LastSuccessAt *string `json:"lastSuccessAt"`
		} `json:"collection"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v（%s）", err, out)
	}
	want := map[string]string{"nodes": "collected", "pods": "not_collected", "deployments": "reused", "daemonSets": "collected", "statefulSets": "collected", "jobs": "collected"}
	for kind, state := range want {
		if c, ok := got.Collection[kind]; !ok || c.State != state || c.LastSuccessAt == nil {
			t.Errorf("%s：%+v，要 %s", kind, c, state)
		}
	}
	if len(got.Collection) != len(want) {
		t.Errorf("collection 有 %d 类：%s", len(got.Collection), out)
	}
	tool, _ := reg.Lookup("get_cluster_overview")
	if !strings.Contains(tool.Description(), "没采到") {
		t.Errorf("说明里没告诉模型没采到不等于没有：%s", tool.Description())
	}
}

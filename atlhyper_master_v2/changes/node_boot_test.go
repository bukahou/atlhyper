package changes

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
)

type fakeBoots struct {
	rows  map[string]database.NodeBoot // 节点名 → 行
	reads int
}

func (f *fakeBoots) ListByCluster(_ context.Context, clusterID string) ([]database.NodeBoot, error) {
	f.reads++
	var out []database.NodeBoot
	for _, r := range f.rows {
		if r.ClusterID == clusterID {
			out = append(out, r)
		}
	}
	return out, nil
}

func (f *fakeBoots) Upsert(_ context.Context, rows []database.NodeBoot) error {
	for _, r := range rows {
		f.rows[r.Node] = r
	}
	return nil
}

// bootNode 一台节点：开机编号、内核、Ready 条件与它最近一次变化的时刻
func bootNode(name, bootID, kernel, ready string, readySince time.Time) cluster.Node {
	return cluster.Node{
		Summary:    cluster.NodeSummary{Name: name, Ready: ready},
		Info:       cluster.NodeInfo{BootID: bootID, KernelVersion: kernel},
		Conditions: []cluster.NodeCondition{{Type: "Ready", Status: ready, LastTransitionTime: readySince}},
	}
}

func bootSnap(at time.Time, nodes ...cluster.Node) *cluster.ClusterSnapshot {
	return &cluster.ClusterSnapshot{FetchedAt: at, Nodes: nodes}
}

func newBootRecorder(boots *fakeBoots) (*ChangeRecorder, *fakeSource, *fakeRepo) {
	src, repo := &fakeSource{}, &fakeRepo{}
	r := NewChangeRecorder(src, repo).WithNodeBoots(boots)
	r.now = func() time.Time { return t0 }
	return r, src, repo
}

func detailOf(t *testing.T, e database.ChangeEvent) map[string]any {
	t.Helper()
	var d map[string]any
	if err := json.Unmarshal([]byte(e.Detail), &d); err != nil {
		t.Fatal(err)
	}
	return d
}

// 主控重启后的第一份快照：库里记着重启前的开机编号与内核 ⇒ 比得出重启与内核变化（主控与节点一起重启时也成立）
func TestNodeBoots_RebootAfterMasterRestart(t *testing.T) {
	boots := &fakeBoots{rows: map[string]database.NodeBoot{
		"n1": {ClusterID: "c1", Node: "n1", BootID: "boot-a", KernelVersion: "7.0.0-43-generic", SeenAt: t0.Add(-time.Hour)},
		"n2": {ClusterID: "c1", Node: "n2", BootID: "boot-x", KernelVersion: "6.8.0-1", SeenAt: t0.Add(-time.Hour)},
	}}
	r, src, repo := newBootRecorder(boots)
	back := t0.Add(-2 * time.Minute)
	src.snap = bootSnap(t0, bootNode("n1", "boot-b", "7.0.0-44-generic", "True", back), bootNode("n2", "boot-x", "6.8.0-1", "True", t0.Add(-48*time.Hour)))
	r.OnSnapshot("c1")

	if len(repo.events) != 1 {
		t.Fatalf("只有重启过的那台记一条：%+v", repo.events)
	}
	e := repo.events[0]
	if e.Kind != KindNodeRebooted || e.EntityKey != "_cluster/node/n1" || !e.At.Equal(back) || e.Origin != OriginUnknown {
		t.Errorf("种类、对象、时刻（回来的那一刻）、来源：%+v", e)
	}
	k, _ := detailOf(t, e)["kernel"].(map[string]any)
	if k["from"] != "7.0.0-43-generic" || k["to"] != "7.0.0-44-generic" {
		t.Errorf("内核前后：%v", e.Detail)
	}
	if got := boots.rows["n1"]; got.BootID != "boot-b" || got.KernelVersion != "7.0.0-44-generic" {
		t.Errorf("库里换成新的开机编号：%+v", got)
	}
	rb := r.RecentNodeReboots("c1", t0.Add(-10*time.Minute))
	if len(rb) != 1 || rb[0].Node != "n1" || !rb[0].At.Equal(back) || rb[0].KernelFrom != "7.0.0-43-generic" || rb[0].KernelTo != "7.0.0-44-generic" {
		t.Errorf("最近的重启：%+v", rb)
	}
	if len(r.RecentNodeReboots("c1", t0)) != 0 || len(r.RecentNodeReboots("c2", t0.Add(-time.Hour))) != 0 {
		t.Error("早于 since 的、别的集群的不给")
	}

	// 同一份再来：不重复记
	r.OnSnapshot("c1")
	if len(repo.events) != 1 || boots.reads != 1 {
		t.Errorf("不重复记、库只读一次：%d 条，读 %d 次", len(repo.events), boots.reads)
	}
}

// 只换了开机编号（内核没变）写当前内核；旧版 Agent 不带开机编号时按内核比；第一次见到的节点只记下来
func TestNodeBoots_KernelSameOldAgentAndFirstSeen(t *testing.T) {
	boots := &fakeBoots{rows: map[string]database.NodeBoot{
		"n1": {ClusterID: "c1", Node: "n1", BootID: "boot-a", KernelVersion: "6.8.0-1", SeenAt: t0.Add(-time.Hour)},
		"n2": {ClusterID: "c1", Node: "n2", KernelVersion: "6.8.0-1", SeenAt: t0.Add(-time.Hour)},
		"n3": {ClusterID: "c1", Node: "n3", KernelVersion: "6.8.0-1", SeenAt: t0.Add(-time.Hour)},
	}}
	r, src, repo := newBootRecorder(boots)
	src.snap = bootSnap(t0,
		bootNode("n1", "boot-b", "6.8.0-1", "True", t0.Add(-time.Minute)),   // 只换了开机编号
		bootNode("n2", "", "6.8.0-2", "True", t0.Add(-time.Minute)),         // 旧版 Agent：内核变了
		bootNode("n3", "", "6.8.0-1", "True", t0.Add(-time.Minute)),         // 旧版 Agent：内核没变 ⇒ 看不出
		bootNode("n4", "boot-new", "6.8.0-1", "True", t0.Add(-time.Minute)), // 第一次见到
	)
	r.OnSnapshot("c1")
	got := map[string]database.ChangeEvent{}
	for _, e := range repo.events {
		got[e.EntityKey] = e
	}
	if len(got) != 2 {
		t.Fatalf("n1、n2 各一条：%+v", repo.events)
	}
	if d := detailOf(t, got["_cluster/node/n1"]); d["kernelVersion"] != "6.8.0-1" || d["kernel"] != nil {
		t.Errorf("内核没变写当前版本：%v", d)
	}
	if k, _ := detailOf(t, got["_cluster/node/n2"])["kernel"].(map[string]any); k["from"] != "6.8.0-1" || k["to"] != "6.8.0-2" {
		t.Errorf("旧版 Agent 按内核比：%v", got["_cluster/node/n2"].Detail)
	}
	if boots.rows["n4"].BootID != "boot-new" {
		t.Errorf("第一次见到的节点记下来：%+v", boots.rows["n4"])
	}
}

// 回来的时刻：Ready 条件早于上次见到（这一轮没重新就绪过）时用这份快照的时刻；这一轮没采到节点时不比
func TestNodeBoots_AtFallbackAndStaleNodes(t *testing.T) {
	boots := &fakeBoots{rows: map[string]database.NodeBoot{
		"n1": {ClusterID: "c1", Node: "n1", BootID: "boot-a", KernelVersion: "6.8.0-1", SeenAt: t0.Add(-time.Minute)},
	}}
	r, src, repo := newBootRecorder(boots)
	stale := bootSnap(t0, bootNode("n1", "boot-b", "6.8.0-1", "True", t0.Add(-time.Hour)))
	stale.StaleKinds = []cluster.StaleKind{{Kind: staleNodes}}
	src.snap = stale
	r.OnSnapshot("c1")
	if len(repo.events) != 0 || boots.rows["n1"].BootID != "boot-a" {
		t.Fatalf("没采到节点的一份不比、不改库：%+v", repo.events)
	}
	src.snap = bootSnap(t0, bootNode("n1", "boot-b", "6.8.0-1", "True", t0.Add(-time.Hour)))
	r.OnSnapshot("c1")
	if len(repo.events) != 1 || !repo.events[0].At.Equal(t0) {
		t.Fatalf("Ready 条件早于上次见到：时刻用这份快照的：%+v", repo.events)
	}
}

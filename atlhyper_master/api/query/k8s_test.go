package query

import (
	"context"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	agentmodel "AtlHyper/model/agent"
	"AtlHyper/model/cluster"
)

// ==================== Mock: datahub.Store (k8s 专用，最小实现) ====================

type mockStoreForK8s struct {
	snapshots map[string]*cluster.ClusterSnapshot
}

func (m *mockStoreForK8s) SetSnapshot(clusterID string, snapshot *cluster.ClusterSnapshot) error {
	return nil
}
func (m *mockStoreForK8s) GetSnapshot(clusterID string) (*cluster.ClusterSnapshot, error) {
	if m.snapshots != nil {
		return m.snapshots[clusterID], nil
	}
	return nil, nil
}
func (m *mockStoreForK8s) UpdateHeartbeat(clusterID, version string) error { return nil }
func (m *mockStoreForK8s) GetAgentStatus(clusterID string) (*agentmodel.AgentStatus, error) {
	return nil, nil
}
func (m *mockStoreForK8s) ListAgents() ([]agentmodel.AgentInfo, error) { return nil, nil }
func (m *mockStoreForK8s) GetEvents(clusterID string) ([]cluster.Event, error) {
	return nil, nil
}
func (m *mockStoreForK8s) GetOTelTimeline(clusterID string, since time.Time) ([]cluster.OTelEntry, error) {
	return nil, nil
}
func (m *mockStoreForK8s) Start() error { return nil }
func (m *mockStoreForK8s) Stop() error  { return nil }

// ==================== Phase 1: 透传方法测试 ====================

func TestGetSnapshot_Delegate(t *testing.T) {
	snapshot := &cluster.ClusterSnapshot{
		ClusterID: "cluster-1",
		Nodes:     []cluster.Node{{Summary: cluster.NodeSummary{Name: "node-1"}}},
	}
	store := &mockStoreForK8s{
		snapshots: map[string]*cluster.ClusterSnapshot{"cluster-1": snapshot},
	}
	svc := &K8sQuery{store: store}

	result, err := svc.GetSnapshot(context.Background(), "cluster-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != snapshot {
		t.Error("expected exact same snapshot pointer (transparent delegation)")
	}
}

func TestGetSnapshot_NoData(t *testing.T) {
	store := &mockStoreForK8s{snapshots: map[string]*cluster.ClusterSnapshot{}}
	svc := &K8sQuery{store: store}

	result, err := svc.GetSnapshot(context.Background(), "unknown")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != nil {
		t.Errorf("expected nil, got %+v", result)
	}
}

// ==================== Phase 2: GetPods 复杂查询测试 ====================

// testPods 构造 5 个测试用 Pod，覆盖不同 namespace/node/phase/metrics 组合
func testPods() []cluster.Pod {
	return []cluster.Pod{
		{
			Summary: cluster.PodSummary{Name: "pod-1", Namespace: "default", NodeName: "node-a"},
			Status:  cluster.PodStatus{Phase: "Running", CPUUsage: "100000000n", MemoryUsage: "2097152Ki"},
		},
		{
			Summary: cluster.PodSummary{Name: "pod-2", Namespace: "default", NodeName: "node-b"},
			Status:  cluster.PodStatus{Phase: "Running", CPUUsage: "2500m", MemoryUsage: "128Mi"},
		},
		{
			Summary: cluster.PodSummary{Name: "pod-3", Namespace: "kube-system", NodeName: "node-a"},
			Status:  cluster.PodStatus{Phase: "Running", CPUUsage: "50m", MemoryUsage: "64Mi"},
		},
		{
			Summary: cluster.PodSummary{Name: "pod-4", Namespace: "kube-system", NodeName: "node-b"},
			Status:  cluster.PodStatus{Phase: "Pending", CPUUsage: "", MemoryUsage: ""},
		},
		{
			Summary: cluster.PodSummary{Name: "pod-5", Namespace: "monitoring", NodeName: "node-a"},
			Status:  cluster.PodStatus{Phase: "Failed", CPUUsage: "1500000000n", MemoryUsage: "2048Mi"},
		},
	}
}

func newK8sSvcWithPods() *K8sQuery {
	store := &mockStoreForK8s{
		snapshots: map[string]*cluster.ClusterSnapshot{
			"cluster-1": {Pods: testPods()},
		},
	}
	return &K8sQuery{store: store}
}

func TestGetPods_NoFilter(t *testing.T) {
	svc := newK8sSvcWithPods()

	result, err := svc.GetPods(context.Background(), "cluster-1", model.PodQueryOpts{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 5 {
		t.Fatalf("expected 5 pods, got %d", len(result))
	}
}

func TestGetPods_NamespaceFilter(t *testing.T) {
	svc := newK8sSvcWithPods()

	result, err := svc.GetPods(context.Background(), "cluster-1", model.PodQueryOpts{Namespace: "kube-system"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 2 {
		t.Fatalf("expected 2 pods in kube-system, got %d", len(result))
	}
	for _, p := range result {
		if p.GetNamespace() != "kube-system" {
			t.Errorf("expected namespace kube-system, got %s for pod %s", p.GetNamespace(), p.Summary.Name)
		}
	}
}

func TestGetPods_NodeNameFilter(t *testing.T) {
	svc := newK8sSvcWithPods()

	result, err := svc.GetPods(context.Background(), "cluster-1", model.PodQueryOpts{NodeName: "node-a"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// pod-1(default/node-a), pod-3(kube-system/node-a), pod-5(monitoring/node-a)
	if len(result) != 3 {
		t.Fatalf("expected 3 pods on node-a, got %d", len(result))
	}
	for _, p := range result {
		if p.GetNodeName() != "node-a" {
			t.Errorf("expected nodeName node-a, got %s for pod %s", p.GetNodeName(), p.Summary.Name)
		}
	}
}

func TestGetPods_PhaseFilter(t *testing.T) {
	svc := newK8sSvcWithPods()

	result, err := svc.GetPods(context.Background(), "cluster-1", model.PodQueryOpts{Phase: "Running"})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// pod-1, pod-2, pod-3 are Running
	if len(result) != 3 {
		t.Fatalf("expected 3 Running pods, got %d", len(result))
	}
	for _, p := range result {
		if p.Status.Phase != "Running" {
			t.Errorf("expected phase Running, got %s for pod %s", p.Status.Phase, p.Summary.Name)
		}
	}
}

func TestGetPods_CombinedFilter(t *testing.T) {
	svc := newK8sSvcWithPods()

	// namespace=default AND nodeName=node-a → only pod-1
	result, err := svc.GetPods(context.Background(), "cluster-1", model.PodQueryOpts{
		Namespace: "default",
		NodeName:  "node-a",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 1 {
		t.Fatalf("expected 1 pod (default+node-a), got %d", len(result))
	}
	if result[0].Summary.Name != "pod-1" {
		t.Errorf("expected pod-1, got %s", result[0].Summary.Name)
	}

	// namespace=kube-system AND phase=Pending → only pod-4
	result2, err := svc.GetPods(context.Background(), "cluster-1", model.PodQueryOpts{
		Namespace: "kube-system",
		Phase:     "Pending",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result2) != 1 {
		t.Fatalf("expected 1 pod (kube-system+Pending), got %d", len(result2))
	}
	if result2[0].Summary.Name != "pod-4" {
		t.Errorf("expected pod-4, got %s", result2[0].Summary.Name)
	}
}

func TestGetPods_Pagination(t *testing.T) {
	svc := newK8sSvcWithPods()

	// Limit=2 → first 2 pods
	result, err := svc.GetPods(context.Background(), "cluster-1", model.PodQueryOpts{Limit: 2})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result) != 2 {
		t.Fatalf("expected 2 pods with limit=2, got %d", len(result))
	}

	// Offset=2, Limit=2 → pods at index 2,3
	result2, err := svc.GetPods(context.Background(), "cluster-1", model.PodQueryOpts{Offset: 2, Limit: 2})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result2) != 2 {
		t.Fatalf("expected 2 pods with offset=2,limit=2, got %d", len(result2))
	}

	// Offset=4 → last 1 pod
	result3, err := svc.GetPods(context.Background(), "cluster-1", model.PodQueryOpts{Offset: 4})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(result3) != 1 {
		t.Fatalf("expected 1 pod with offset=4, got %d", len(result3))
	}
}

func TestGetPods_RawUsageForLaterParsing(t *testing.T) {
	svc := newK8sSvcWithPods()

	result, err := svc.GetPods(context.Background(), "cluster-1", model.PodQueryOpts{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	// 用量不在查询层改写：占上限的百分比、节点合计等都按原始的 K8s 数量解析
	if result[0].Status.CPUUsage != "100000000n" || result[0].Status.MemoryUsage != "2097152Ki" {
		t.Errorf("pod-1 用量照原样：%q %q", result[0].Status.CPUUsage, result[0].Status.MemoryUsage)
	}
}

func TestGetPods_NoSnapshot(t *testing.T) {
	store := &mockStoreForK8s{snapshots: map[string]*cluster.ClusterSnapshot{}}
	svc := &K8sQuery{store: store}

	result, err := svc.GetPods(context.Background(), "unknown", model.PodQueryOpts{})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if result != nil {
		t.Errorf("expected nil, got %+v", result)
	}
}

// 不正常的在前：出错（Failed）→ 有问题（Pending）→ 其余；同一档里重启多的在前，再按快照顺序
func TestGetPods_SortAbnormal(t *testing.T) {
	svc := newK8sSvcWithPods()
	snap, _ := svc.store.GetSnapshot("cluster-1")
	for i := 0; i < 3; i++ { // pod-1..3 正常运行
		snap.Pods[i].Status.Conditions = []cluster.PodCondition{{Type: "Ready", Status: "True"}}
	}
	snap.Pods[2].Status.Restarts = 7 // pod-3 正常但重启多
	result, err := svc.GetPods(context.Background(), "cluster-1", model.PodQueryOpts{SortBy: model.PodSortAbnormal})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range result {
		names = append(names, p.Summary.Name)
	}
	if want := "pod-5 pod-4 pod-3 pod-1 pod-2"; strings.Join(names, " ") != want {
		t.Errorf("顺序 %v，要 %s", names, want)
	}
}

// 被节点赶走、替它的已经在跑的，排在所有正常的后面；还没有谁替它的仍在最前
func TestGetPods_SortAbnormal_ReplacedLast(t *testing.T) {
	svc := newK8sSvcWithPods()
	snap, _ := svc.store.GetSnapshot("cluster-1")
	born := time.Date(2026, 1, 2, 3, 0, 0, 0, time.UTC)
	shell := func(name, owner string) cluster.Pod {
		return cluster.Pod{Summary: cluster.PodSummary{Name: name, Namespace: "shop", OwnerKind: "StatefulSet", OwnerName: owner, CreatedAt: born},
			Status: cluster.PodStatus{Phase: "Failed", Reason: cluster.PodReasonEvicted, Restarts: 9}}
	}
	ready := cluster.Pod{Summary: cluster.PodSummary{Name: "db-new", Namespace: "shop", OwnerKind: "StatefulSet", OwnerName: "db", CreatedAt: born.Add(time.Hour)},
		Status: cluster.PodStatus{Phase: "Running", Conditions: []cluster.PodCondition{{Type: "Ready", Status: "True"}}}}
	snap.Pods = []cluster.Pod{shell("db-old", "db"), ready, shell("cache-old", "cache")}
	result, err := svc.GetPods(context.Background(), "cluster-1", model.PodQueryOpts{SortBy: model.PodSortAbnormal})
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, p := range result {
		names = append(names, p.Summary.Name)
	}
	if want := "cache-old db-new db-old"; strings.Join(names, " ") != want {
		t.Errorf("顺序 %v，要 %s", names, want)
	}
}

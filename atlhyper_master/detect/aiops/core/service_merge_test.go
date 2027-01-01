package core

import (
	"context"
	"sort"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/baseline"
	"AtlHyper/atlhyper_master/detect/aiops/correlator"
	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/detect/aiops/risk"
	"AtlHyper/atlhyper_master/detect/aiops/statemachine"
	"AtlHyper/atlhyper_master/intake/datahub/memory"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
	"AtlHyper/model_v3/slo"
)

const mergeCluster = "c1"

// mergeEngine 引擎的建图、基线、风险、状态机、事件存储（真实 SQLite）都装上；时钟每轮走一分钟
type mergeEngine struct {
	*engine
	store   *memory.MemoryStore
	clock   time.Time
	created []string // 建事件的主体，按发生顺序
}

func newMergeEngine(t *testing.T) *mergeEngine {
	t.Helper()
	return newMergeEngineOn(t, openIncidentRepo(t))
}

// newMergeEngineOn 同 newMergeEngine，事件存到给定的库（模拟主控重启：同一个库、新的引擎）
func newMergeEngineOn(t *testing.T, incidentRepo database.AIOpsIncidentRepository) *mergeEngine {
	t.Helper()
	m := &mergeEngine{store: memory.NewMemoryStore(time.Hour, time.Hour), clock: time.Now()}
	m.engine = &engine{
		store:         m.store,
		corr:          correlator.NewCorrelator(),
		stateManager:  baseline.NewStateManager(nil),
		scorer:        risk.NewScorer(nil),
		incidentStore: incident.NewStore(incidentRepo),
		anomalyCache:  make(map[string][]*aiops.AnomalyResult),
		bgCtx:         context.Background(),
	}
	m.sm = statemachine.NewStateMachine(smTransitions{m.engine}, incident.NewIncidentID)
	m.sm.SetClock(func() time.Time { return m.clock })
	m.SubscribeTransitions(func(tr aiops.IncidentTransition) {
		if tr.Kind == aiops.TransitionCreated {
			m.created = append(m.created, tr.SubjectKey)
		}
	})
	return m
}

// round 喂一份快照、跑一轮，时钟走一分钟
func (m *mergeEngine) round(t *testing.T, snap *cluster.ClusterSnapshot) {
	t.Helper()
	if err := m.store.SetSnapshot(mergeCluster, snap); err != nil {
		t.Fatal(err)
	}
	m.OnSnapshot(mergeCluster)
	m.clock = m.clock.Add(time.Minute)
}

func (m *mergeEngine) riskKeys() []string {
	var keys []string
	for k := range m.scorer.GetEntityRiskMap(mergeCluster) {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func (m *mergeEngine) createdSubjects() []string {
	out := append([]string(nil), m.created...)
	sort.Strings(out)
	return out
}

// baselineCount 实体某个指标的基线学了几轮；没有这条基线为 0
func (m *mergeEngine) baselineCount(entityKey, metric string) int64 {
	for _, s := range m.GetBaseline(mergeCluster, entityKey).States {
		if s.MetricName == metric {
			return s.Count
		}
	}
	return 0
}

// mergeSnap 两个服务。gateway：Deployment gateway（Pod 在 CrashLoopBackOff）、K8s Service gateway 选中它、
// Ingress 对象与入口指标都按 K8s 名指向它，链路里叫 suffix 加在 gateway 后的名字、标了 Deployment gateway、错误率 50%，
// 调用 checkout。checkout 同样（Pod 正常、请求正常）。另有一个没接链路的 K8s Service db
func mergeSnap(suffix string) *cluster.ClusterSnapshot {
	gw, co := "gateway"+suffix, "checkout"+suffix
	now := time.Now().UTC()
	return &cluster.ClusterSnapshot{
		ClusterID: mergeCluster,
		Nodes:     []cluster.Node{{Summary: cluster.NodeSummary{Name: "n1"}}},
		Deployments: []cluster.Deployment{
			{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "gateway", Replicas: 1}},
			{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "checkout", Replicas: 1}},
		},
		ReplicaSets: []cluster.ReplicaSet{
			{CommonMeta: kube.CommonMeta{Namespace: "shop", Name: "gateway-7d", OwnerKind: "Deployment", OwnerName: "gateway"}},
			{CommonMeta: kube.CommonMeta{Namespace: "shop", Name: "checkout-5c", OwnerKind: "Deployment", OwnerName: "checkout"}},
		},
		Pods: []cluster.Pod{
			{
				Summary:    cluster.PodSummary{Namespace: "shop", Name: "gateway-7d-a", OwnerKind: "ReplicaSet", OwnerName: "gateway-7d", NodeName: "n1"},
				Labels:     map[string]string{"app": "gateway"},
				Containers: []cluster.PodContainerDetail{{Name: "app", State: "waiting", StateReason: "CrashLoopBackOff"}},
			},
			{
				Summary:    cluster.PodSummary{Namespace: "shop", Name: "checkout-5c-a", OwnerKind: "ReplicaSet", OwnerName: "checkout-5c", NodeName: "n1"},
				Labels:     map[string]string{"app": "checkout"},
				Containers: []cluster.PodContainerDetail{{Name: "app", State: "running", Ready: true}},
			},
			{
				Summary:    cluster.PodSummary{Namespace: "shop", Name: "db-0", OwnerKind: "StatefulSet", OwnerName: "db", NodeName: "n1"},
				Labels:     map[string]string{"app": "db"},
				Containers: []cluster.PodContainerDetail{{Name: "db", State: "running", Ready: true}},
			},
		},
		StatefulSets: []cluster.StatefulSet{{Summary: cluster.StatefulSetSummary{Namespace: "shop", Name: "db"}}},
		Services: []cluster.Service{
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "gateway"}, Selector: map[string]string{"app": "gateway"}},
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "checkout"}, Selector: map[string]string{"app": "checkout"}},
			{Summary: cluster.ServiceSummary{Namespace: "shop", Name: "db"}, Selector: map[string]string{"app": "db"}},
		},
		Ingresses: []cluster.Ingress{{
			Summary: cluster.IngressSummary{Namespace: "shop", Name: "web"},
			Spec: cluster.IngressSpec{Rules: []cluster.IngressRule{{Host: "shop.example.com", Paths: []cluster.IngressPath{
				{Path: "/", Backend: &cluster.IngressBackend{Type: "Service", Service: &cluster.IngressServiceBackend{Name: "gateway"}}},
			}}}},
		}},
		OTel: &cluster.OTelSnapshot{
			APMServices: []apm.APMService{
				{Namespace: "shop", Name: gw, Workload: "gateway", SuccessRate: 0.5, RPS: 10, P99Ms: 120},
				{Namespace: "shop", Name: co, Workload: "checkout", SuccessRate: 1, RPS: 5, P99Ms: 40},
			},
			APMTopology: &apm.Topology{
				Nodes: []apm.TopologyNode{
					{Id: "shop/" + gw, Name: gw, Namespace: "shop", Type: "service"},
					{Id: "shop/" + co, Name: co, Namespace: "shop", Type: "service"},
				},
				Edges: []apm.TopologyEdge{{Source: "shop/" + gw, Target: "shop/" + co, CallCount: 100}},
			},
			SLOIngress: []slo.IngressSLO{{ServiceKey: "shop/gateway", ErrorRate: 0, AvgMs: 30}},
			ServiceWorkloads: []apm.ServiceWorkload{
				{Namespace: "shop", Service: co, Workload: "checkout", LastSeen: now},
				{Namespace: "shop", Service: gw, Workload: "gateway", LastSeen: now},
			},
		},
	}
}

// prod 的情形：链路名与 K8s 名相同。依赖图、实体、开出的事件与合并之前一模一样
// （期望值是在合并之前的代码上跑出来的）
func TestServiceMerge_SameNamesUnchanged(t *testing.T) {
	m := newMergeEngine(t)
	for range 4 {
		m.round(t, mergeSnap(""))
	}

	if got, want := correlator.Fingerprint(m.GetGraph(mergeCluster)), sameNamesGraphFingerprint; got != want {
		t.Errorf("依赖图指纹 = %s, want %s（合并前）", got, want)
	}
	wantKeys := []string{
		"_cluster/node/n1",
		"shop/ingress/gateway",
		"shop/ingress/web",
		"shop/pod/checkout-5c-a",
		"shop/pod/db-0",
		"shop/pod/gateway-7d-a",
		"shop/service/checkout",
		"shop/service/db",
		"shop/service/gateway",
	}
	if got := m.riskKeys(); !equalStrings(got, wantKeys) {
		t.Errorf("实体 = %v, want %v", got, wantKeys)
	}
	wantCreated := []string{"shop/deployment/gateway", "shop/service/gateway"}
	if got := m.createdSubjects(); !equalStrings(got, wantCreated) {
		t.Errorf("开出的事件主体 = %v, want %v", got, wantCreated)
	}
	if n := m.baselineCount("shop/service/gateway", "apm_rps"); n != 4 {
		t.Errorf("链路名实体的基线学了 %d 轮, want 4", n)
	}
}

// sameNamesGraphFingerprint 同名快照在合并之前的代码上建出的依赖图指纹
const sameNamesGraphFingerprint = "c46d4425e90054335234e1a3144fc4dd811a5c9b379fdeb98be2cc1bb312f931"

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// dev 的情形：链路名（gateway-dev）与 K8s 名（gateway）不同。引擎里只有链路名一个服务实体：
// Pod、Ingress 对象、入口指标都连到它；服务一级只开一起事件。与同名时一样，只差名字
func TestServiceMerge_RenamedServiceOneEntity(t *testing.T) {
	m := newMergeEngine(t)
	for range 4 {
		m.round(t, mergeSnap("-dev"))
	}

	wantKeys := []string{
		"_cluster/node/n1",
		"shop/ingress/gateway",
		"shop/ingress/web",
		"shop/pod/checkout-5c-a",
		"shop/pod/db-0",
		"shop/pod/gateway-7d-a",
		"shop/service/checkout-dev",
		"shop/service/db",
		"shop/service/gateway-dev",
	}
	if got := m.riskKeys(); !equalStrings(got, wantKeys) {
		t.Errorf("实体 = %v, want %v", got, wantKeys)
	}
	wantCreated := []string{"shop/deployment/gateway", "shop/service/gateway-dev"}
	if got := m.createdSubjects(); !equalStrings(got, wantCreated) {
		t.Errorf("开出的事件主体 = %v, want %v（服务一级只开一起）", got, wantCreated)
	}
	g := m.GetGraph(mergeCluster)
	for _, want := range []struct{ from, to, typ string }{
		{"shop/service/gateway-dev", "shop/pod/gateway-7d-a", "selects"},
		{"shop/ingress/web", "shop/service/gateway-dev", "routes_to"},
		{"shop/ingress/gateway", "shop/service/gateway-dev", "routes_to"},
		{"shop/service/gateway-dev", "shop/service/checkout-dev", "calls"},
	} {
		if !hasEdge(g, want.from, want.to, want.typ) {
			t.Errorf("缺边 %s -%s-> %s", want.from, want.typ, want.to)
		}
	}
	if n := g.Nodes["shop/service/gateway-dev"]; n == nil || n.Name != "gateway-dev" || n.Type != "service" {
		t.Errorf("链路名节点：%+v", n)
	}
}

// 服务闲下来（不在最近的服务列表里），且 Agent 已忘掉（超过 7 天）、只剩 Master 记下的对应：实体键不变，基线不清
func TestServiceMerge_IdleServiceKeepsEntityAndBaseline(t *testing.T) {
	m := newMergeEngine(t)
	for range 3 {
		m.round(t, mergeSnap("-dev"))
	}
	if n := m.baselineCount("shop/service/gateway-dev", "apm_rps"); n != 3 {
		t.Fatalf("有请求时学了 %d 轮, want 3", n)
	}

	idle := mergeSnap("-dev")
	idle.OTel.APMServices, idle.OTel.APMTopology = nil, nil
	for i := range idle.OTel.ServiceWorkloads {
		idle.OTel.ServiceWorkloads[i].LastSeen = time.Now().Add(-8 * 24 * time.Hour)
	}
	for range 3 {
		m.round(t, idle)
	}
	keys := m.riskKeys()
	if !containsString(keys, "shop/service/gateway-dev") || containsString(keys, "shop/service/gateway") {
		t.Errorf("闲着时实体键应仍是链路名：%v", keys)
	}
	if n := m.baselineCount("shop/service/gateway-dev", "apm_rps"); n != 3 {
		t.Errorf("闲着时基线应保留（3 轮），实际 %d", n)
	}
}

// 快照没带 OTel（Agent 刚启动、第一份还没查完 ClickHouse）：服务、入口的基线这一轮不判、不清
func TestServiceMerge_SnapshotWithoutOTelKeepsBaselines(t *testing.T) {
	m := newMergeEngine(t)
	for range 3 {
		m.round(t, mergeSnap("-dev"))
	}
	noOTel := mergeSnap("-dev")
	noOTel.OTel = nil
	m.round(t, noOTel)
	for _, b := range []struct{ key, metric string }{
		{"shop/service/gateway-dev", "apm_rps"},
		{"shop/ingress/gateway", "error_rate"},
	} {
		if n := m.baselineCount(b.key, b.metric); n != 3 {
			t.Errorf("%s 的 %s 基线应保留（3 轮），实际 %d", b.key, b.metric, n)
		}
	}
	// Pod 照常判：不在快照里的 Pod 的基线清掉
	gone := mergeSnap("-dev")
	gone.OTel = nil
	gone.Pods = gone.Pods[1:]
	m.round(t, gone)
	if n := m.baselineCount("shop/pod/gateway-7d-a", "restart_count"); n != 0 {
		t.Errorf("已不在的 Pod 的基线应清掉，实际还有 %d 轮", n)
	}
}

func hasEdge(g *aiops.DependencyGraph, from, to, typ string) bool {
	for _, e := range g.Edges {
		if e.From == from && e.To == to && e.Type == typ {
			return true
		}
	}
	return false
}

func containsString(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

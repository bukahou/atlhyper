package core

import (
	"context"
	"sort"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/baseline"
	"AtlHyper/atlhyper_master_v2/aiops/correlator"
	"AtlHyper/atlhyper_master_v2/aiops/incident"
	"AtlHyper/atlhyper_master_v2/aiops/risk"
	"AtlHyper/atlhyper_master_v2/aiops/statemachine"
	"AtlHyper/atlhyper_master_v2/datahub/memory"
	"AtlHyper/model_v3"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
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
	m := &mergeEngine{store: memory.NewMemoryStore(time.Hour, time.Hour, time.Hour), clock: time.Now()}
	m.engine = &engine{
		store:         m.store,
		corr:          correlator.NewCorrelator(),
		stateManager:  baseline.NewStateManager(nil),
		scorer:        risk.NewScorer(nil),
		incidentStore: incident.NewStore(openIncidentRepo(t)),
		anomalyCache:  make(map[string][]*aiops.AnomalyResult),
		bgCtx:         context.Background(),
	}
	m.sm = statemachine.NewStateMachine(m.engine, incident.NewIncidentID)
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
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "gateway-7d", OwnerKind: "Deployment", OwnerName: "gateway"}},
			{CommonMeta: model_v3.CommonMeta{Namespace: "shop", Name: "checkout-5c", OwnerKind: "Deployment", OwnerName: "checkout"}},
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

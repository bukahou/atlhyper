// 测试用的事件、成员、时间线与集群里的对象
package investigation

import (
	"context"
	"fmt"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/cogroup"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/model/cluster"
	"AtlHyper/model/testtools"
)

var holdOpened = time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC)

// holdDetail 到点时的样子：clearing = 风险已回落在确认中；activeSeconds 累计异常
func holdDetail(id string, clearing bool, activeSeconds int64) *aiops.IncidentDetail {
	d := &aiops.IncidentDetail{Incident: aiops.Incident{ID: id, ClusterID: "cluster-1", State: aiops.StateIncident, Severity: "critical",
		StartedAt: holdOpened, CreatedAt: holdOpened, DurationS: activeSeconds}}
	d.ActiveSeconds = activeSeconds
	if clearing {
		d.Clearing = aiops.NewIncidentClearing(holdOpened.Add(30*time.Second), holdOpened.Add(630*time.Second), holdOpened.Add(2*time.Minute))
	}
	return d
}

func openResumeDB(t *testing.T) *database.DB {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	return db
}

func createBudgetIncident(t *testing.T, db *database.DB, id string) {
	t.Helper()
	at := time.Now().UTC().Add(-60 * time.Second).Truncate(time.Second)
	if err := db.AIOpsIncident.CreateIncident(context.Background(), &database.AIOpsIncident{ID: id, ClusterID: "cluster-1", State: "warning", Severity: "high",
		Subject: "shop/deployment/" + id, Source: database.IncidentSourceCondition, ConditionID: "cond-" + id, StartedAt: at, CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
}

func probeIncident(id, host string, at time.Time) *database.AIOpsIncident {
	return &database.AIOpsIncident{ID: id, ClusterID: "cluster-1", State: "incident", Severity: "high", Subject: "_cluster/host/" + host,
		Source: database.IncidentSourceDetector, DetectorKey: string(model.DetectorProbeUnreachable), DetectorTarget: host,
		StartedAt: at, CreatedAt: at, CoGroupID: "inc-a"}
}

// nodeGroupRows 节点那一起 + 组员（规则都是这台节点的）
func nodeGroupRows(at time.Time, members int) []*database.AIOpsIncident {
	rule := cogroup.NodeRule("node-a")
	rows := []*database.AIOpsIncident{{ID: "inc-node", ClusterID: "c1", Subject: "_cluster/node/node-a", Source: database.IncidentSourceDetected,
		CreatedAt: at.Add(5 * time.Second), CoGroupID: "inc-node", CoGroupRule: rule, Severity: "high", State: "warning"}}
	for i := 1; i <= members; i++ {
		rows = append(rows, &database.AIOpsIncident{ID: fmt.Sprintf("inc-m%02d", i), ClusterID: "c1", Subject: fmt.Sprintf("ns-%02d/deployment/app-%02d", i, i),
			Source: database.IncidentSourceDetected, CreatedAt: at, CoGroupID: "inc-node", CoGroupRule: rule, Severity: "medium", State: "warning"})
	}
	return rows
}

func crashIncident(id, pod, group string, at time.Time) *database.AIOpsIncident {
	return &database.AIOpsIncident{ID: id, ClusterID: "cluster-1", State: "incident", Severity: "medium", Source: database.IncidentSourceDetected,
		Subject: "shop/pod/" + pod, RootCause: "shop/pod/" + pod, CoGroupID: group, StartedAt: at, CreatedAt: at}
}

func makeTestIncident() *database.AIOpsIncident {
	return &database.AIOpsIncident{
		ID:        "inc-test-001",
		ClusterID: "cluster-1",
		State:     "incident",
		Severity:  "high",
		RootCause: "node/worker-3",
		PeakRisk:  0.85, // 核心层刻度 [0,1]
		StartedAt: time.Now().Add(-30 * time.Minute),
		DurationS: 1800,
		CreatedAt: time.Now().Add(-30 * time.Minute),
	}
}

func makeTestEntities() []*database.AIOpsIncidentEntity {
	return []*database.AIOpsIncidentEntity{
		{IncidentID: "inc-test-001", EntityKey: "node/worker-3", EntityType: "node", RLocal: 0.9, RFinal: 0.9, Role: "root_cause"},
		{IncidentID: "inc-test-001", EntityKey: "default/pod/api-abc", EntityType: "pod", RLocal: 0.6, RFinal: 0.78, Role: "affected"},
		{IncidentID: "inc-test-001", EntityKey: "default/service/api", EntityType: "service", RLocal: 0.5, RFinal: 0.85, Role: "symptom"},
	}
}

func makeTestTimeline() []*database.AIOpsIncidentTimeline {
	now := time.Now()
	return []*database.AIOpsIncidentTimeline{
		{ID: 1, IncidentID: "inc-test-001", Timestamp: now.Add(-30 * time.Minute), EventType: "anomaly_detected", EntityKey: "node/worker-3", Detail: "内存使用率超过基线 3.2σ"},
		{ID: 2, IncidentID: "inc-test-001", Timestamp: now.Add(-28 * time.Minute), EventType: "state_change", EntityKey: "node/worker-3", Detail: "Healthy → Warning"},
		{ID: 3, IncidentID: "inc-test-001", Timestamp: now.Add(-25 * time.Minute), EventType: "state_escalated", EntityKey: "node/worker-3", Detail: "Warning → Incident"},
	}
}

var linkT0 = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)

// linkFixture 源头 inc-root（Deployment shop/checkout）与两起受影响的：网关服务 inc-gw（升级过）、入口 inc-web；
// 另有一起无关的同时段事件 inc-other。gw、web 也在同时段的列表里
func linkFixture(self string) (*linksRepo, fakeLinks) {
	esc := linkT0.Add(3 * time.Minute)
	rows := map[string]*database.AIOpsIncident{
		"inc-root":  {ID: "inc-root", ClusterID: "c1", State: "incident", Severity: "high", Subject: "shop/deployment/checkout", RootCause: "shop/pod/checkout-x", StartedAt: linkT0, EscalatedAt: &esc, CreatedAt: linkT0},
		"inc-gw":    {ID: "inc-gw", ClusterID: "c1", State: "incident", Severity: "medium", Subject: "shop/service/gateway", RootCause: "shop/service/gateway", StartedAt: linkT0.Add(time.Minute), EscalatedAt: &esc, CreatedAt: linkT0.Add(time.Minute)},
		"inc-web":   {ID: "inc-web", ClusterID: "c1", State: "recovery", Severity: "low", Subject: "shop/ingress/web", RootCause: "shop/ingress/web", StartedAt: linkT0.Add(2 * time.Minute), CreatedAt: linkT0.Add(2 * time.Minute)},
		"inc-other": {ID: "inc-other", ClusterID: "c1", State: "warning", Severity: "low", Subject: "pay/service/ledger", RootCause: "pay/service/ledger", StartedAt: linkT0, CreatedAt: linkT0},
	}
	repo := &linksRepo{
		mockIncidentRepo: &mockIncidentRepo{incident: rows[self], listed: []*database.AIOpsIncident{rows["inc-gw"], rows["inc-web"], rows["inc-other"], rows["inc-root"]}},
		byID:             rows,
		signalsOf: map[string][]*database.AIOpsIncidentSignal{
			"inc-gw": {{IncidentID: "inc-gw", EntityKey: "shop/service/gateway", Metric: "apm_high_error_rate", Detail: "错误率 42.0%", MaxScore: 0.9, FirstSeen: linkT0, LastSeen: linkT0}},
		},
	}
	gwPath := []aiops.LinkPathStep{{EntityKey: "shop/service/gateway"}, {EntityKey: "shop/service/checkout", Edge: "calls"}, {EntityKey: "shop/pod/checkout-x", Edge: "selects"}}
	webPath := []aiops.LinkPathStep{{EntityKey: "shop/ingress/web"}, {EntityKey: "shop/service/gateway", Edge: "routes_to"}, {EntityKey: "shop/service/checkout", Edge: "calls"}}
	ref := func(id string, path []aiops.LinkPathStep) aiops.IncidentLinkRef {
		at := linkT0.Add(4 * time.Minute)
		return aiops.IncidentLinkRef{IncidentID: id, Subject: rows[id].Subject, Path: path, LinkedAt: &at}
	}
	rootFromGW := ref("inc-root", gwPath)
	links := fakeLinks{
		root:     map[string]*aiops.IncidentLinkRef{"inc-gw": &rootFromGW},
		impacted: map[string][]aiops.IncidentLinkRef{"inc-root": {ref("inc-gw", gwPath), ref("inc-web", webPath)}},
		affected: map[string][]aiops.IncidentAffected{"inc-root": affectedFixture()},
	}
	return repo, links
}

// affectedFixture 源头那一起记下的被连带对象：调它失败的服务、5xx 的入口、探测失败的域名
func affectedFixture() []aiops.IncidentAffected {
	t0 := time.Date(2026, 12, 1, 10, 0, 10, 0, time.UTC)
	pct := func(v float64) *float64 { return &v }
	return []aiops.IncidentAffected{
		{EntityKey: "shop/service/storefront", Kind: "service", Via: "shop/service/checkout", Edge: "calls", Source: aiops.ImpactSourceCallerEdge,
			FirstSeen: t0, LastSeen: t0.Add(17 * time.Second), FailedCalls: 27, PeakErrorPct: pct(4.4)},
		{EntityKey: "shop/ingress/storefront", Kind: "ingress", Via: "shop/service/storefront", Edge: "routes_to", Source: aiops.ImpactSourceIngressSLO,
			FirstSeen: t0, LastSeen: t0.Add(17 * time.Second), FailedCalls: 29, PeakErrorPct: pct(1.7)},
		{EntityKey: "_cluster/host/shop.example.com", Kind: "external", Via: "shop/ingress/storefront", Edge: "serves", Source: aiops.ImpactSourceProbe,
			FirstSeen: t0, LastSeen: t0.Add(20 * time.Second), FailedCalls: 3},
	}
}

func podWith(ns, name string, containers ...cluster.PodContainerDetail) cluster.Pod {
	p := cluster.Pod{Containers: containers}
	p.Summary.Name, p.Summary.Namespace = name, ns
	return p
}

const (
	sandboxOld = "shop-dev/pod/plan-sandbox-b56f49589-4lhhm"
	sandboxNew = "shop-dev/pod/plan-sandbox-5ff8866974-8w5dz"
	sandboxDep = "shop-dev/deployment/plan-sandbox"
)

// 方案链路真跑后的一起事件：库里的根因是滚动出来的新 Pod（改版前的旧数据），时间线里有方案的三步
func sandboxIncident() *mockIncidentRepo {
	t0 := time.Date(2026, 12, 4, 11, 39, 42, 0, time.UTC)
	row := func(offset time.Duration, kind, entity, detail string) *database.AIOpsIncidentTimeline {
		return &database.AIOpsIncidentTimeline{IncidentID: "inc-1", Timestamp: t0.Add(offset), EventType: kind, EntityKey: entity, Detail: detail}
	}
	return &mockIncidentRepo{
		incident: &database.AIOpsIncident{ID: "inc-1", ClusterID: "c1", State: "recovery", Severity: "critical", Subject: sandboxDep,
			RootCause: sandboxNew, PeakRisk: 0.9, StartedAt: t0, DurationS: 11000, CreatedAt: t0.Add(2 * time.Minute)},
		entities: []*database.AIOpsIncidentEntity{
			{IncidentID: "inc-1", EntityKey: sandboxNew, EntityType: "pod", RLocal: 0.85, RFinal: 0.6, Role: "root_cause"},
			{IncidentID: "inc-1", EntityKey: sandboxOld, EntityType: "pod", RLocal: 0.95, RFinal: 0.83, Role: "affected"},
		},
		signals: []*database.AIOpsIncidentSignal{
			{IncidentID: "inc-1", EntityKey: sandboxOld, Metric: "container_anomaly", FirstSeen: t0.Add(2 * time.Minute)},
			{IncidentID: "inc-1", EntityKey: sandboxNew, Metric: "is_running", FirstSeen: t0.Add(3*time.Hour + 14*time.Minute)},
		},
		timeline: []*database.AIOpsIncidentTimeline{
			row(2*time.Minute, aiops.TimelineStateChange, sandboxOld, "状态变更: healthy → warning"),
			row(2*time.Minute, aiops.TimelineAnomalyDetected, sandboxOld, "容器异常: 容器 web: CrashLoopBackOff"),
			row(7*time.Minute, aiops.TimelineStateChange, sandboxOld, "状态变更 → incident (风险 88)"),
			row(9*time.Minute, aiops.TimelineSeverityRaised, sandboxOld, "严重度升高 → critical (风险 90)"),
			row(2*time.Hour+53*time.Minute, aiops.TimelinePlanApproved, sandboxDep, `{"planId":"plan-1","change":"set_resources","actor":"alice"}`),
			row(2*time.Hour+53*time.Minute, aiops.TimelinePlanExecuted, sandboxDep, `{"planId":"plan-1","change":"set_resources"}`),
			row(3*time.Hour+3*time.Minute, aiops.TimelineRecoveryStarted, sandboxOld, "状态变更 → recovery (风险 0)"),
			row(3*time.Hour+3*time.Minute, aiops.TimelinePlanSucceeded, sandboxDep, `{"planId":"plan-1","change":"set_resources","code":"criteria_met"}`),
		},
		listed: []*database.AIOpsIncident{
			{ID: "inc-2", ClusterID: "c1", State: "incident", RootCause: "shop-dev/pod/plan-sandbox-sts-0", PeakRisk: 0.94, StartedAt: t0},
		},
	}
}

const hiddenNS = "example-testing"

var hiddenList = testtools.List{Namespaces: testtools.Namespaces{hiddenNS}}

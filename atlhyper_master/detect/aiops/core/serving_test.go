package core

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// 工作负载主体挂上这一轮真采到的副本数；这一类沿用上一轮时不挂（不封顶），别的主体不挂
func TestAttachServing(t *testing.T) {
	snap := &cluster.ClusterSnapshot{Deployments: []cluster.Deployment{{Summary: cluster.DeploymentSummary{Namespace: "shop", Name: "checkout", Replicas: 2, Available: 2, Updated: 1}}}}
	risks := func() map[string]*aiops.SubjectRisk {
		return map[string]*aiops.SubjectRisk{
			"shop/deployment/checkout": {SubjectKey: "shop/deployment/checkout", RFinal: 1},
			"shop/service/checkout":    {SubjectKey: "shop/service/checkout", RFinal: 1},
		}
	}
	got := risks()
	attachServing(got, snap)
	if s := got["shop/deployment/checkout"].Serving; s == nil || *s != (aiops.WorkloadReplicas{Desired: 2, Available: 2, Updated: 1}) {
		t.Fatalf("工作负载：%+v", s)
	}
	if got["shop/service/checkout"].Serving != nil {
		t.Fatal("服务不挂副本数")
	}
	snap.StaleKinds = []cluster.StaleKind{{Kind: cluster.StaleKindDeployments}}
	got = risks()
	attachServing(got, snap)
	if got["shop/deployment/checkout"].Serving != nil {
		t.Fatal("沿用上一轮的不挂")
	}
}

// 封顶那一条只落库，不发给订阅者（通知、调查、复盘），也不进归组
func TestOnTransition_SeverityCappedNotPublished(t *testing.T) {
	db := openIncidentDB(t)
	e := newIncidentEngine(db.AIOpsIncident)
	seen := readBackOnReceive(e, db)
	at := time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC)
	created, _, high := createdAndEscalated(at)
	e.OnTransition(context.Background(), created, high)
	capped := apiChange(aiops.TransitionSeverityCapped, at.Add(time.Minute), high)
	capped.SeverityCap = &aiops.SeverityCap{Reason: aiops.SeverityCapReplicasAvailable, RiskSeverity: "critical", Ceiling: "high", Available: 1, Desired: 1}
	e.OnTransition(context.Background(), capped, high)
	if len(*seen) != 1 || (*seen)[0] != "created:true" {
		t.Fatalf("订阅者收到：%v", *seen)
	}
	rows, err := db.AIOpsIncident.GetTimeline(context.Background(), created.IncidentID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, r := range rows {
		found = found || r.EventType == aiops.TimelineSeverityCapped
	}
	if !found {
		t.Fatal("封顶那一条没落库")
	}
}

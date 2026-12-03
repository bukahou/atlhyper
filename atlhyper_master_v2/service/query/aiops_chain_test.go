package query

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/podmetrics"
)

type chainEngine struct {
	mockAIOpsEngine
	detail *aiops.IncidentDetail
}

func (e *chainEngine) GetIncidentDetail(context.Context, string) *aiops.IncidentDetail {
	return e.detail
}

type countingPodSeries struct{ calls atomic.Int32 }

func (c *countingPodSeries) PodSeries(context.Context, string, string, string, string, podmetrics.Window) (*model.PodSeriesView, error) {
	c.calls.Add(1)
	return nil, nil
}

// 取一环的证据不经 Agent 取 Pod 曲线（点一环不再把整条链重算一遍）；取整条链时照取
func TestLaneEvidence_DoesNotFetchPodSeries(t *testing.T) {
	now := time.Date(2026, 12, 3, 5, 0, 0, 0, time.UTC)
	pod := aiops.IncidentMember{EntityKey: "shop/pod/web-1", EntityType: "pod", Namespace: "shop", Name: "web-1"}
	engine := &chainEngine{detail: &aiops.IncidentDetail{
		Incident: aiops.Incident{ID: "inc-1", ClusterID: "c1", State: aiops.StateIncident, StartedAt: now.Add(-10 * time.Minute), RootCause: pod.EntityKey},
		Members:  []aiops.IncidentMember{pod},
	}}
	pods := &countingPodSeries{}
	q := NewAIOpsQuery(nil, engine, nil, nil)
	q.podSeries = pods

	ev, err := q.GetLaneEvidence(context.Background(), "inc-1", pod.EntityKey, now, false)
	if err != nil || ev == nil {
		t.Fatalf("证据：%v %v", ev, err)
	}
	if n := pods.calls.Load(); n != 0 {
		t.Errorf("取证据时不取 Pod 曲线，实际取了 %d 次", n)
	}
	if _, err := q.GetIncidentChain(context.Background(), "inc-1", now); err != nil {
		t.Fatal(err)
	}
	if n := pods.calls.Load(); n != 1 {
		t.Errorf("取整条链时照取 Pod 曲线：%d 次", n)
	}
}

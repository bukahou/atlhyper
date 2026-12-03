package query

import (
	"context"
	"errors"
	"fmt"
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

type similarEngine struct {
	chainEngine
	patterns []*aiops.IncidentPattern
	err      error
	since    time.Time
	entity   string
}

func (e *similarEngine) GetIncidentPatterns(_ context.Context, _, entityKey string, since time.Time) ([]*aiops.IncidentPattern, error) {
	e.entity, e.since = entityKey, since
	return e.patterns, e.err
}

// 以前出过类似的：同一主体、这起开始前 30 天里的（不含这一起和它之后的），新的在前、最多 5 起，平均持续
func TestIncidentSimilar(t *testing.T) {
	start := time.Date(2026, 12, 3, 5, 0, 0, 0, time.UTC)
	cur := &aiops.IncidentDetail{Incident: aiops.Incident{ID: "inc-now", ClusterID: "c1", Subject: "shop/deployment/web", StartedAt: start}}
	var past []*aiops.Incident
	for i := 1; i <= 7; i++ {
		past = append(past, &aiops.Incident{ID: fmt.Sprintf("inc-%d", i), StartedAt: start.Add(-time.Duration(i) * 24 * time.Hour), DurationS: int64(i * 60), Severity: "high", State: aiops.StateStable})
	}
	past = append(past, &aiops.Incident{ID: "inc-now", StartedAt: start}, &aiops.Incident{ID: "inc-later", StartedAt: start.Add(time.Hour)})
	engine := &similarEngine{chainEngine: chainEngine{detail: cur}, patterns: []*aiops.IncidentPattern{{Incidents: past}}}
	q := NewAIOpsQuery(nil, engine, nil, nil)

	got, err := q.GetAIOpsIncidentDetail(context.Background(), "inc-now")
	if err != nil {
		t.Fatal(err)
	}
	s := got.Similar
	if engine.entity != "shop/deployment/web" || !engine.since.Equal(start.Add(-30*24*time.Hour)) {
		t.Errorf("按主体、往前 30 天查：%s %v", engine.entity, engine.since)
	}
	if s == nil || s.WindowDays != 30 || s.Count != 7 || s.AvgDurationS != 240 || len(s.Recent) != 5 || s.Recent[0].ID != "inc-1" || s.Recent[4].ID != "inc-5" {
		t.Fatalf("以前的 7 起、最近 5 起新的在前：%+v", s)
	}

	engine.patterns = nil
	if got, _ := q.GetAIOpsIncidentDetail(context.Background(), "inc-now"); got.Similar == nil || got.Similar.Count != 0 || got.Similar.Recent == nil {
		t.Errorf("以前没出过：0 起、空数组：%+v", got.Similar)
	}
	engine.err = errors.New("库被锁")
	if got, err := q.GetAIOpsIncidentDetail(context.Background(), "inc-now"); err != nil || got.Similar != nil {
		t.Errorf("查失败：这一段为 null（不说成没出过），详情照给：%v %+v", err, got.Similar)
	}
}

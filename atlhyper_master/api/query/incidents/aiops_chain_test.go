package incidents

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/api/query/querytest"
	"AtlHyper/atlhyper_master/intake/podmetrics"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model/cluster"
)

type chainEngine struct {
	querytest.MockAIOpsEngine
	detail *aiops.IncidentDetail
}

func (e *chainEngine) GetIncidentDetail(context.Context, string) (*aiops.IncidentDetail, error) {
	return e.detail, nil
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
	q.PodSeries = pods

	ev, err := q.GetLaneEvidence(context.Background(), "inc-1", pod.EntityKey, now, model.EvidenceAccess{})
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
	if s == nil || s.WindowDays != 30 || s.Count != 7 || s.MedianDurationS == nil || *s.MedianDurationS != 240 || s.MaxDurationS != 420 || len(s.Recent) != 5 || s.Recent[0].ID != "inc-1" || s.Recent[4].ID != "inc-5" {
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

// conditionList 告警条件表只用到 List
type conditionList struct {
	database.AlertConditionRepository
	rows []*database.AlertCondition
}

func (c conditionList) List(context.Context, string) ([]*database.AlertCondition, error) {
	return c.rows, nil
}

// 一个服务挂两个域名，探测条件盯的是按字母序排第二的 b：入口一环与最上面的外部一行画 b，不画 a
func TestIncidentChain_ExternalFollowsTriggeringHost(t *testing.T) {
	now := time.Date(2026, 12, 3, 5, 0, 0, 0, time.UTC)
	ing := aiops.IncidentMember{EntityKey: "shop/ingress/web", EntityType: "ingress", Namespace: "shop", Name: "web"}
	engine := &chainEngine{detail: &aiops.IncidentDetail{
		Incident: aiops.Incident{ID: "inc-1", ClusterID: "c1", State: aiops.StateIncident, StartedAt: now.Add(-10 * time.Minute), RootCause: ing.EntityKey,
			Source: database.IncidentSourceCondition, ConditionID: "cond-b"},
		Members: []aiops.IncidentMember{ing},
	}}
	snap := &cluster.ClusterSnapshot{Routes: cluster.HostRoutesFrom(map[string][]string{"a.example.com": {"shop/web"}, "b.example.com": {"shop/web"}})}
	q := NewAIOpsQuery(&querytest.MockStoreForK8s{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": snap}}, engine, nil, nil)
	q.Conditions = conditionList{rows: []*database.AlertCondition{
		{ID: "cond-a", TargetJSON: `{"kind":"host","name":"a.example.com"}`},
		{ID: "cond-b", TargetJSON: `{"kind":"host","name":"b.example.com"}`},
	}}
	c, err := q.GetIncidentChain(context.Background(), "inc-1", now)
	if err != nil {
		t.Fatal(err)
	}
	hosts := map[string]string{}
	for _, l := range c.Lanes {
		hosts[l.Type] = l.Entity.Host
	}
	if hosts["ingress"] != "b.example.com" || hosts["external"] != "b.example.com" {
		t.Errorf("按触发的那个域名画：%v", hosts)
	}

	// 条件并进别的事件（时间线里记着并入的条件）同样按它盯的域名
	engine.detail.Source, engine.detail.ConditionID = database.IncidentSourceDetected, ""
	engine.detail.Timeline = []*aiops.IncidentTimeline{{EventType: aiops.TimelineConditionMatched, Detail: `{"conditionId":"cond-b","condition":"b 打不开"}`}}
	if c, _ = q.GetIncidentChain(context.Background(), "inc-1", now); c.Lanes[0].Entity.Host != "b.example.com" {
		t.Errorf("并入的条件：%+v", c.Lanes[0].Entity)
	}
	// 没有探测条件：照旧取字母序第一个
	engine.detail.Timeline = nil
	if c, _ = q.GetIncidentChain(context.Background(), "inc-1", now); c.Lanes[0].Entity.Host != "a.example.com" {
		t.Errorf("没有条件时：%+v", c.Lanes[0].Entity)
	}
}

// 自带检测（从外面打不开、证书快到期）开的、或并进来的事件：入口一环与外部一行按它盯的域名画（不查条件表）
func TestIncidentChain_ExternalFollowsDetectorHost(t *testing.T) {
	now := time.Date(2026, 12, 5, 5, 0, 0, 0, time.UTC)
	ing := aiops.IncidentMember{EntityKey: "shop/ingress/web", EntityType: "ingress", Namespace: "shop", Name: "web"}
	engine := &chainEngine{detail: &aiops.IncidentDetail{
		Incident: aiops.Incident{ID: "inc-1", ClusterID: "c1", State: aiops.StateIncident, StartedAt: now.Add(-10 * time.Minute), RootCause: ing.EntityKey,
			Source: database.IncidentSourceDetector, Detector: &aiops.IncidentDetector{Key: "probe_unreachable", Target: "b.example.com"}},
		Members: []aiops.IncidentMember{ing},
	}}
	snap := &cluster.ClusterSnapshot{Routes: cluster.HostRoutesFrom(map[string][]string{"a.example.com": {"shop/web"}, "b.example.com": {"shop/web"}})}
	q := NewAIOpsQuery(&querytest.MockStoreForK8s{Snapshots: map[string]*cluster.ClusterSnapshot{"c1": snap}}, engine, nil, nil)
	hostsOf := func() map[string]string {
		c, err := q.GetIncidentChain(context.Background(), "inc-1", now)
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]string{}
		for _, l := range c.Lanes {
			out[l.Type] = l.Entity.Host
		}
		return out
	}
	if h := hostsOf(); h["ingress"] != "b.example.com" || h["external"] != "b.example.com" {
		t.Errorf("自带检测开的：%v", h)
	}
	engine.detail.Source, engine.detail.Detector = database.IncidentSourceDetected, nil
	engine.detail.Timeline = []*aiops.IncidentTimeline{{EventType: aiops.TimelineConditionMatched, Detail: `{"conditionId":"","condition":"","severity":"medium","detectorKey":"cert_expiring","target":"b.example.com"}`}}
	if h := hostsOf(); h["external"] != "b.example.com" {
		t.Errorf("自带检测并进来的：%v", h)
	}
}

type fixedTargets struct{ v *model.ConditionTargetView }

func (f fixedTargets) DescribeTarget(context.Context, string) (*model.ConditionTargetView, error) {
	return f.v, nil
}

// 告警条件盯的是一种错误时，这个服务一环的链路证据看那一种错误（样例与次数走势），不看「最慢的请求」；别的服务、别的来源照旧
func TestLaneEvidence_ErrorGroupFocus(t *testing.T) {
	now := time.Date(2026, 12, 3, 5, 0, 0, 0, time.UTC)
	svc := aiops.IncidentMember{EntityKey: "shop/service/gateway", EntityType: "service", Namespace: "shop", Name: "gateway"}
	other := aiops.IncidentMember{EntityKey: "shop/service/web", EntityType: "service", Namespace: "shop", Name: "web"}
	engine := &chainEngine{detail: &aiops.IncidentDetail{
		Incident: aiops.Incident{ID: "inc-1", ClusterID: "c1", State: aiops.StateIncident, StartedAt: now.Add(-10 * time.Minute), RootCause: svc.EntityKey,
			Source: database.IncidentSourceCondition, ConditionID: "cond-1"},
		Members: []aiops.IncidentMember{svc, other},
	}}
	q := NewAIOpsQuery(nil, engine, nil, nil)
	q.Targets = fixedTargets{&model.ConditionTargetView{Kind: model.ConditionTargetErrorGroup, Name: "0123456789abcdef",
		ErrorGroup: &model.ConditionTargetError{Fingerprint: "0123456789abcdef", Service: "gateway", Namespace: "shop"}}}
	ev, err := q.GetLaneEvidence(context.Background(), "inc-1", svc.EntityKey, now, model.EvidenceAccess{})
	if err != nil || ev.TraceFocus != model.TraceFocusErrorGroup || ev.ErrorGroup != "0123456789abcdef" {
		t.Errorf("盯的那个服务：%+v %v", ev, err)
	}
	if ev, _ = q.GetLaneEvidence(context.Background(), "inc-1", other.EntityKey, now, model.EvidenceAccess{}); ev.TraceFocus != model.TraceFocusLatency || ev.ErrorGroup != "" {
		t.Errorf("别的服务照旧看慢请求：%+v", ev)
	}
	engine.detail.Source = database.IncidentSourceDetected
	if ev, _ = q.GetLaneEvidence(context.Background(), "inc-1", svc.EntityKey, now, model.EvidenceAccess{}); ev.TraceFocus != model.TraceFocusLatency {
		t.Errorf("不是条件开的照旧：%+v", ev)
	}
}

// 组员的详情带顶上那一行（源头还在进行）；没有关联的没有
func TestIncidentDetail_RootNote(t *testing.T) {
	member := &aiops.IncidentDetail{Incident: aiops.Incident{ID: "inc-m", ClusterID: "c1", Subject: "shop/service/checkout", State: aiops.StateIncident,
		RootIncidentID: "inc-root", Root: &aiops.IncidentLinkRef{IncidentID: "inc-root", SubjectName: "node-a", State: aiops.StateIncident}}}
	q := NewAIOpsQuery(nil, &similarEngine{chainEngine: chainEngine{detail: member}}, nil, nil)
	got, err := q.GetAIOpsIncidentDetail(context.Background(), "inc-m")
	if err != nil || got.RootNote == nil || got.RootNote.Code != aiops.RootNoteUnder || got.RootNote.RootIncidentID != "inc-root" {
		t.Fatalf("组员：%+v %v", got.RootNote, err)
	}
	alone := &aiops.IncidentDetail{Incident: aiops.Incident{ID: "inc-a", ClusterID: "c1", Subject: "shop/service/gateway", State: aiops.StateIncident}}
	q = NewAIOpsQuery(nil, &similarEngine{chainEngine: chainEngine{detail: alone}}, nil, nil)
	if got, _ := q.GetAIOpsIncidentDetail(context.Background(), "inc-a"); got.RootNote != nil {
		t.Errorf("没有关联：%+v", got.RootNote)
	}
}

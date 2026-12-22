package core

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/datahub"
)

// stuckStep 开事件路上的一步卡住：第一次走到时报 entered，等 release 才往下走
type stuckStep struct {
	once             sync.Once
	entered, release chan struct{}
}

func newStuckStep() *stuckStep {
	return &stuckStep{entered: make(chan struct{}), release: make(chan struct{})}
}

func (s *stuckStep) hold() {
	s.once.Do(func() { close(s.entered) })
	<-s.release
}

// 三种会卡住的步：写事件库、读维护时段、读发布记录。只有 east 的卡
type stuckIncidentRepo struct {
	database.AIOpsIncidentRepository
	*stuckStep
}

func (r stuckIncidentRepo) CreateIncident(ctx context.Context, inc *database.AIOpsIncident) error {
	if inc.ClusterID == "east" {
		r.hold()
	}
	return r.AIOpsIncidentRepository.CreateIncident(ctx, inc)
}

type stuckWindows struct{ *stuckStep }

func (j stuckWindows) Expect(_ context.Context, q aiops.InterruptionQuery) (*aiops.ExpectedInterruption, error) {
	if q.ClusterID == "east" {
		j.hold()
	}
	return nil, nil
}

func (stuckWindows) Review(context.Context, aiops.ExpectedInterruption, aiops.InterruptionQuery) aiops.InterruptionReview {
	return aiops.InterruptionReview{Verdict: aiops.InterruptionHold}
}

type stuckReleases struct{ *stuckStep }

func (r stuckReleases) SyncedReleaseOf(_ context.Context, clusterID, _ string, _, _ time.Time) (*aiops.SyncedRelease, error) {
	if clusterID == "east" {
		r.hold()
	}
	return nil, nil
}

func subjectRisk(subject string, rFinal float64) map[string]*aiops.SubjectRisk {
	member := &aiops.EntityRisk{EntityKey: subject, EntityType: "deployment", RLocal: rFinal, RFinal: rFinal}
	return map[string]*aiops.SubjectRisk{subject: {SubjectKey: subject, RFinal: rFinal, Lead: member, Members: []*aiops.EntityRisk{member}}}
}

// within 做完 fn 用了多久；到 limit 还没做完算等住了
func within(t *testing.T, what string, limit time.Duration, fn func()) {
	t.Helper()
	done := make(chan struct{})
	start := time.Now()
	go func() { defer close(done); fn() }()
	select {
	case <-done:
		t.Logf("%s：%s", what, time.Since(start).Round(time.Microsecond))
	case <-time.After(limit):
		t.Errorf("%s：等了 %s 还没好", what, limit)
	}
}

// 一个集群开事件时卡在写库、读维护时段或读发布记录上：别的集群的评估、事件列表与详情、这个集群自己「回落了没有」的读取都不等它；
// 放开之后事件照常落库、照常发出
func TestSlowStep_OthersDoNotWait(t *testing.T) {
	for _, name := range []string{"写事件库", "读维护时段", "读发布记录"} {
		t.Run(name, func(t *testing.T) {
			db := openIncidentDB(t)
			stuck := newStuckStep()
			clock := time.Date(2026, 12, 1, 6, 0, 0, 0, time.UTC)
			cfg := EngineConfig{Store: datahub.NewStore(datahub.Config{}), IncidentRepo: db.AIOpsIncident, GraphRepo: db.AIOpsGraph, BaselineRepo: db.AIOpsBaseline, Now: func() time.Time { return clock }}
			switch name {
			case "写事件库":
				cfg.IncidentRepo = stuckIncidentRepo{db.AIOpsIncident, stuck}
			case "读维护时段":
				cfg.Expected = stuckWindows{stuck}
			case "读发布记录":
				cfg.Releases = stuckReleases{stuck}
			}
			e := NewEngine(cfg).(*engine)
			ctx := context.Background()
			var mu sync.Mutex
			var published []string
			e.SubscribeTransitions(func(tr aiops.IncidentTransition) {
				mu.Lock()
				defer mu.Unlock()
				published = append(published, fmt.Sprintf("%s %s", tr.ClusterID, tr.Kind))
			})

			// west 先有一起进行中的事件
			west, east := subjectRisk("shop/deployment/cart", 0.4), subjectRisk("shop/deployment/checkout", 0.4)
			for range 3 {
				e.sm.Evaluate(ctx, "west", west)
				clock = clock.Add(time.Minute)
			}
			open, _, err := e.GetIncidents(ctx, aiops.IncidentQueryOpts{Limit: 10})
			if err != nil || len(open) != 1 {
				t.Fatalf("前提：west 有一起：%d %v", len(open), err)
			}
			for range 2 {
				e.sm.Evaluate(ctx, "east", east)
				clock = clock.Add(time.Minute)
			}

			done := make(chan struct{})
			go func() { defer close(done); e.sm.Evaluate(ctx, "east", east) }()
			<-stuck.entered

			const limit = 2 * time.Second
			within(t, "west 的评估", limit, func() { e.sm.Evaluate(ctx, "west", west) })
			within(t, "事件列表", limit, func() { _, _, _ = e.GetIncidents(ctx, aiops.IncidentQueryOpts{Limit: 10}) })
			within(t, "事件详情", limit, func() { _, _ = e.GetIncidentDetail(ctx, open[0].ID) })
			within(t, "east 自己的读取", limit, func() {
				e.IncidentClearingSince("east", "shop/deployment/checkout", "inc-x")
				e.sm.ActiveIncidents("east")
			})
			close(stuck.release)
			<-done
			mu.Lock()
			defer mu.Unlock()
			if want := []string{"west created", "east created"}; !slices.Equal(published, want) {
				t.Errorf("发出的变化 %v，应为 %v", published, want)
			}
			if list, _, _ := e.GetIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: "east", Limit: 10}); len(list) != 1 {
				t.Errorf("放开之后应落库：%d 起", len(list))
			}
		})
	}
}

package snapshot

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/metrics"
)

// 各台节点上装了 Agent、节点指标查得了满 5 分钟、一台节点的读数都没有：快照里说一声；有读数、没装、还没到时候的不说
func TestGetOTelSnapshot_NodeMetricsOverdue(t *testing.T) {
	long, just := time.Now().Add(-time.Hour), time.Now().Add(-time.Minute)
	node := []metrics.NodeMetrics{{NodeName: "node-1"}}
	for name, tc := range map[string]struct {
		nodes []metrics.NodeMetrics
		since time.Time
		want  bool
	}{
		"装了，一台都没有": {[]metrics.NodeMetrics{}, long, true},
		"装了，有读数":   {node, long, false},
		"才起来":      {[]metrics.NodeMetrics{}, just, false},
		"没有装":      {[]metrics.NodeMetrics{}, time.Time{}, false},
	} {
		s := newDedupService(&dedupCounters{}, tc.nodes, nil)
		WithNodeAgents(!tc.since.IsZero())(s)
		s.nodeAgentsSince = tc.since
		got := s.getOTelSnapshot(t.Context())
		if got.NodeMetricsOverdue != tc.want {
			t.Errorf("%s：%v，要 %v", name, got.NodeMetricsOverdue, tc.want)
		}
		if got.NodeAgentsInstalled == tc.since.IsZero() { // 主控据此才说得出哪台断了
			t.Errorf("%s：装没装写成 %v", name, got.NodeAgentsInstalled)
		}
	}
}

// 从节点指标头一次查得了起等：本程序比存储先起来，存储起了十分钟的话，那十分钟里 Agent 本来就送不进来
func TestGetOTelSnapshot_NodeAgentsAwaitedFromFirstAnswer(t *testing.T) {
	s := newDedupService(&dedupCounters{}, nil, nil)
	WithNodeAgents(true)(s)
	q := &nodeListRepo{OTelDashboardRepository: s.dashboardRepo, fail: true}
	s.dashboardRepo = q
	s.getOTelSnapshot(t.Context())
	if !s.nodeAgentsSince.IsZero() {
		t.Error("没查成的不算")
	}
	q.fail, s.otelDashboardCacheTime = false, time.Time{}
	before := time.Now()
	s.getOTelSnapshot(t.Context())
	first := s.nodeAgentsSince
	if first.Before(before) {
		t.Errorf("要从查得了的这一刻起，得 %v", first)
	}
	s.otelDashboardCacheTime = time.Time{}
	s.getOTelSnapshot(t.Context())
	if !s.nodeAgentsSince.Equal(first) {
		t.Error("之后不再往后挪")
	}
}

type nodeListRepo struct {
	repository.OTelDashboardRepository
	fail bool
}

func (r *nodeListRepo) ListAllNodeMetrics(context.Context) ([]metrics.NodeMetrics, error) {
	if r.fail {
		return nil, errors.New("connection refused")
	}
	return []metrics.NodeMetrics{}, nil
}

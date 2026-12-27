package snapshot

import (
	"testing"
	"time"

	"AtlHyper/model_v3/metrics"
)

// 各台节点上装了 Agent、Station 起来满 5 分钟、一台节点的读数都没有：快照里说一声；有读数、没装、还没到时候的不说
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
		WithNodeAgents(tc.since)(s)
		got := s.getOTelSnapshot(t.Context())
		if got.NodeMetricsOverdue != tc.want {
			t.Errorf("%s：%v，要 %v", name, got.NodeMetricsOverdue, tc.want)
		}
		if got.NodeAgentsInstalled == tc.since.IsZero() { // 主控据此才说得出哪台断了
			t.Errorf("%s：装没装写成 %v", name, got.NodeAgentsInstalled)
		}
	}
}

package insight

import (
	"context"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// snapSource 固定的快照与进行中的事件；按 expected 筛
type snapSource struct {
	snap      *cluster.ClusterSnapshot
	incidents []*aiops.Incident
}

func (s snapSource) GetSnapshot(context.Context, string) (*cluster.ClusterSnapshot, error) {
	return s.snap, nil
}

func (s snapSource) GetAIOpsIncidents(_ context.Context, opts aiops.IncidentQueryOpts) ([]*aiops.Incident, int, error) {
	var out []*aiops.Incident
	for _, inc := range s.incidents {
		if opts.Expected != aiops.ExpectedExclude || !inc.IsExpected() {
			out = append(out, inc)
		}
	}
	return out, len(out), nil
}

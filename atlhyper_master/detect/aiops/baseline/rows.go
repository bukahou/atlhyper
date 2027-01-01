package baseline

import (
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// rows.go 一条基线与库里的一行互换：学到的，与出事之后另外留着的平时（keeper.go）

func rowOf(state *aiops.BaselineState, k *keeper) *database.AIOpsBaselineState {
	row := &database.AIOpsBaselineState{ClusterID: state.ClusterID, EntityKey: state.EntityKey, MetricName: state.MetricName,
		EMA: state.EMA, Variance: state.Variance, Count: state.Count, UpdatedAt: state.UpdatedAt}
	if k != nil && k.clean != nil {
		row.Clean = &database.AIOpsCleanBaseline{EMA: k.clean.ema, Variance: k.clean.variance, Since: k.since}
	}
	return row
}

func fromRow(s *database.AIOpsBaselineState) (*aiops.BaselineState, *keeper) {
	state := &aiops.BaselineState{ClusterID: s.ClusterID, EntityKey: s.EntityKey, MetricName: s.MetricName,
		EMA: s.EMA, Variance: s.Variance, Count: s.Count, UpdatedAt: s.UpdatedAt}
	k := &keeper{}
	if c := s.Clean; c != nil {
		k.clean, k.since = &usualMark{c.Since, c.EMA, c.Variance}, c.Since
	}
	return state, k
}

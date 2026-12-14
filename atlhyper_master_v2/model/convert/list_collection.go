package convert

import (
	"time"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// ListCollectionOf 一类资源（staleKind 是采集器的类别名，见 cluster.StaleKind*）在这份快照里到 now 为止的采集情况。
// 各类资源列表、交给模型的清单都经这一个函数，判断在 cluster.CollectionOf
func ListCollectionOf(snap *cluster.ClusterSnapshot, staleKind string, now time.Time) model.ListCollection {
	c := snap.CollectionOf(staleKind, now)
	out := model.ListCollection{State: c.State}
	if !c.LastSuccessAt.IsZero() {
		at := c.LastSuccessAt.UTC().Truncate(time.Second).Format(time.RFC3339)
		out.LastSuccessAt = &at
	}
	if c.Reason != "" {
		reason := c.Reason
		out.Reason = &reason
	}
	return out
}

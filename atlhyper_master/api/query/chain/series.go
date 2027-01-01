package chain

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

type point struct {
	at time.Time
	v  float64
}

// snapshotSeries 快照里每分钟一点的节点指标（最近 1 小时）。服务、入口、依赖的曲线不取快照（见 Build）
type snapshotSeries struct {
	nodes map[string]*cluster.NodeMetricsTimeSeries
}

func seriesSource(snap *cluster.ClusterSnapshot) snapshotSeries {
	s := snapshotSeries{nodes: map[string]*cluster.NodeMetricsTimeSeries{}}
	if snap == nil || snap.OTel == nil {
		return s
	}
	for i := range snap.OTel.NodeMetricsSeries {
		ts := &snap.OTel.NodeMetricsSeries[i]
		s.nodes[ts.NodeName] = ts
	}
	return s
}

// oldest 快照里节点指标最早的一点（判断事件是不是早于保留的窗口）；没有任何序列时为零值
func (s snapshotSeries) oldest() time.Time {
	var t time.Time
	for _, ts := range s.nodes {
		if len(ts.Points) > 0 && (t.IsZero() || ts.Points[0].Timestamp.Before(t)) {
			t = ts.Points[0].Timestamp
		}
	}
	return t
}

// forMember 节点画内存（百分比）；其余返回 nil
func (s snapshotSeries) forMember(m aiops.IncidentMember) (*model.ChainMetric, []point) {
	switch m.EntityType {
	case "node":
		ts := s.nodes[m.Name]
		if ts == nil {
			return nil, nil
		}
		pts := make([]point, 0, len(ts.Points))
		for _, p := range ts.Points {
			pts = append(pts, point{p.Timestamp, p.MemPct})
		}
		return &model.ChainMetric{Key: model.ChainMetricNodeMemory, Unit: "percent"}, pts
	}
	return nil, nil
}

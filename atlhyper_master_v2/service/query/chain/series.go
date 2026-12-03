package chain

import (
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/slo"
)

type point struct {
	at time.Time
	v  float64
}

// snapshotSeries 快照里每分钟一点的预聚合（最近 1 小时）
type snapshotSeries struct {
	apm   map[string]*cluster.APMServiceTimeSeries
	nodes map[string]*cluster.NodeMetricsTimeSeries
	slo   map[string]*cluster.SLOServiceTimeSeries // 按「命名空间/服务」（入口按后端服务记）
}

func seriesSource(snap *cluster.ClusterSnapshot) snapshotSeries {
	s := snapshotSeries{apm: map[string]*cluster.APMServiceTimeSeries{}, nodes: map[string]*cluster.NodeMetricsTimeSeries{},
		slo: map[string]*cluster.SLOServiceTimeSeries{}}
	if snap == nil || snap.OTel == nil {
		return s
	}
	for i := range snap.OTel.SLOTimeSeries {
		ts := &snap.OTel.SLOTimeSeries[i]
		s.slo[ts.ServiceName] = ts
	}
	for i := range snap.OTel.APMTimeSeries {
		ts := &snap.OTel.APMTimeSeries[i]
		s.apm[ts.Namespace+"/"+ts.ServiceName] = ts
	}
	for i := range snap.OTel.NodeMetricsSeries {
		ts := &snap.OTel.NodeMetricsSeries[i]
		s.nodes[ts.NodeName] = ts
	}
	return s
}

// oldest 快照里最早的一点（判断事件是不是早于保留的窗口）；没有任何序列时为零值
func (s snapshotSeries) oldest() time.Time {
	var t time.Time
	for _, ts := range s.apm {
		if len(ts.Points) > 0 && (t.IsZero() || ts.Points[0].Timestamp.Before(t)) {
			t = ts.Points[0].Timestamp
		}
	}
	for _, ts := range s.nodes {
		if len(ts.Points) > 0 && (t.IsZero() || ts.Points[0].Timestamp.Before(t)) {
			t = ts.Points[0].Timestamp
		}
	}
	for _, ts := range s.slo {
		if len(ts.Points) > 0 && (t.IsZero() || ts.Points[0].Timestamp.Before(t)) {
			t = ts.Points[0].Timestamp
		}
	}
	return t
}

// forMember 这个成员画什么：入口画错误率（百分数），服务画 P95（毫秒），节点画内存（百分比）；其余返回 nil
func (s snapshotSeries) forMember(m aiops.IncidentMember) (*model.ChainMetric, []point) {
	switch m.EntityType {
	case "ingress":
		ts := s.slo[slo.ServiceKey(m.Namespace, m.Name)]
		if ts == nil {
			return nil, nil
		}
		pts := make([]point, 0, len(ts.Points))
		for _, p := range ts.Points {
			pts = append(pts, point{p.Timestamp, p.ErrorRate})
		}
		return &model.ChainMetric{Key: model.ChainMetricIngressErrorRate, Unit: "percent"}, pts
	case "service":
		ts := s.apm[m.Namespace+"/"+m.Name]
		if ts == nil {
			return nil, nil
		}
		pts := make([]point, 0, len(ts.Points))
		for _, p := range ts.Points {
			pts = append(pts, point{p.Timestamp, p.P95Ms})
		}
		return &model.ChainMetric{Key: model.ChainMetricServiceP95, Unit: "ms"}, pts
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

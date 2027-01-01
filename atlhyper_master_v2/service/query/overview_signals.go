package query

import (
	"context"
	"sort"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/cluster"
)

const overviewMinutes = 60

// GetOverviewSignals 总览简报用的全站数据：入口 SLO 每分钟的预聚合加成全站序列，加上看着几个服务与节点、有哪些信号
// （入口达标数不在这里：与 SLO 页同一份，见 GetSLOSummary）
func (q *OTelQuery) GetOverviewSignals(ctx context.Context, clusterID string) (*model.OverviewSignals, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil {
		return nil, err
	}
	if snap == nil {
		return nil, model.ErrSnapshotNotReady
	}
	return overviewSignals(snap), nil
}

func overviewSignals(snap *cluster.ClusterSnapshot) *model.OverviewSignals {
	out := &model.OverviewSignals{Ingresses: []model.IngressNow{}, EntryHosts: map[string]string{}, Basis: basisOf(snap), Nodes: len(snap.Nodes)}
	otel := snap.OTel
	if otel == nil {
		return out
	}
	if len(otel.SLOSiteSeries) > 0 {
		agentSiteSeries(out, otel.SLOSiteSeries)
	} else {
		siteSeries(out, otel.SLOTimeSeries)
	}
	services := map[[2]string]bool{}
	for i := range otel.APMServices {
		services[[2]string{otel.APMServices[i].Namespace, otel.APMServices[i].Name}] = true
	}
	out.Services = len(services)
	if len(otel.SLOIngress) > 0 {
		out.Failed = new(int64)
	}
	for _, in := range otel.SLOIngress {
		*out.Failed += in.TotalErrors
		out.Requests += in.TotalRequests
		out.P95Estimated = out.P95Estimated || in.LatencyCoarse && in.TotalRequests > 0
		name := in.DisplayName
		if name == "" {
			name = in.ServiceKey
		}
		if hosts := snap.HostsOf(in.ServiceKey); len(hosts) > 0 {
			out.EntryHosts[in.ServiceKey] = hosts[0]
		}
		out.Ingresses = append(out.Ingresses, model.IngressNow{Name: name, RPS: in.RPS, P95Ms: in.P95Ms})
	}
	sort.SliceStable(out.Ingresses, func(i, j int) bool { return out.Ingresses[i].P95Ms > out.Ingresses[j].P95Ms })
	return out
}

// agentSiteSeries Agent 算好的全站时序（P95 是各入口的延迟桶相加后取的分位）：最近一分钟往前 60 分钟，没有点的分钟为 nil
func agentSiteSeries(out *model.OverviewSignals, points []cluster.SLOSitePoint) {
	byMinute := make(map[time.Time]cluster.SLOSitePoint, len(points))
	var latest time.Time
	for _, p := range points {
		m := p.Timestamp.UTC().Truncate(time.Minute)
		byMinute[m] = p
		if m.After(latest) {
			latest = m
		}
	}
	for i := overviewMinutes - 1; i >= 0; i-- {
		m := latest.Add(-time.Duration(i) * time.Minute)
		out.Minutes = append(out.Minutes, m)
		p, ok := byMinute[m]
		if !ok {
			out.RPS, out.ErrorPct, out.P95Ms = append(out.RPS, nil), append(out.ErrorPct, nil), append(out.P95Ms, nil)
			continue
		}
		out.RPS = append(out.RPS, ptr(p.RPS))
		if p.RPS > 0 {
			out.ErrorPct = append(out.ErrorPct, ptr(p.ErrorRate))
		} else {
			out.ErrorPct = append(out.ErrorPct, nil)
		}
		if p.P95Ms != nil && p.RPS > 0 {
			out.P95Ms = append(out.P95Ms, ptr(*p.P95Ms))
		} else {
			out.P95Ms = append(out.P95Ms, nil)
		}
	}
}

// siteSeries 旧版 Agent 没带全站时序时：各入口每分钟的点加成全站 —— 请求量相加、错误率按请求量加权；
// P95 留空（分位数不能按请求量加权平均，⛔ 不拿它充数）
func siteSeries(out *model.OverviewSignals, series []cluster.SLOServiceTimeSeries) {
	type acc struct{ rps, errW float64 }
	byMinute := map[time.Time]*acc{}
	var latest time.Time
	for _, s := range series {
		for _, p := range s.Points {
			m := p.Timestamp.UTC().Truncate(time.Minute)
			a := byMinute[m]
			if a == nil {
				a = &acc{}
				byMinute[m] = a
			}
			a.rps += p.RPS
			a.errW += p.RPS * p.ErrorRate
			if m.After(latest) {
				latest = m
			}
		}
	}
	if latest.IsZero() {
		return
	}
	for i := overviewMinutes - 1; i >= 0; i-- {
		m := latest.Add(-time.Duration(i) * time.Minute)
		out.Minutes = append(out.Minutes, m)
		a := byMinute[m]
		if a == nil {
			out.RPS, out.ErrorPct, out.P95Ms = append(out.RPS, nil), append(out.ErrorPct, nil), append(out.P95Ms, nil)
			continue
		}
		out.RPS = append(out.RPS, ptr(a.rps))
		if a.rps > 0 {
			out.ErrorPct = append(out.ErrorPct, ptr(a.errW/a.rps))
		} else {
			out.ErrorPct = append(out.ErrorPct, nil)
		}
		out.P95Ms = append(out.P95Ms, nil)
	}
}

// basisOf 快照里有哪些信号（简报写「依据链路、指标……」）
func basisOf(snap *cluster.ClusterSnapshot) []string {
	basis := []string{}
	if o := snap.OTel; o != nil {
		if len(o.APMServices) > 0 {
			basis = append(basis, "traces")
		}
		if len(o.MetricsNodes) > 0 || len(o.SLOIngress) > 0 {
			basis = append(basis, "metrics")
		}
		if o.LogsSummary != nil && o.LogsSummary.TotalEntries > 0 {
			basis = append(basis, "logs")
		}
	}
	if len(snap.Events) > 0 {
		basis = append(basis, "k8s_events")
	}
	return basis
}

func ptr(v float64) *float64 { return &v }

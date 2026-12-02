package chain

import (
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// maxDependencyLanes 依赖行最多几行（按调用次数取最多的）：下游很多时只看最忙的几个
const maxDependencyLanes = 5

// dependencyTarget 一个下游与调用它最多的那个服务成员
type dependencyTarget struct {
	edge apm.TopologyEdge
	kind string // service / database / external
}

// dependencyTargets 事件里的服务成员调用的下游（服务拓扑里的调用关系）：下游本身已是事件成员的不算；
// 几个成员调同一个下游时取调用次数最多的那条；按调用次数从多到少，最多 maxDependencyLanes 个
func dependencyTargets(members []aiops.IncidentMember, topo *apm.Topology) []dependencyTarget {
	if topo == nil {
		return nil
	}
	callers, memberSvc := map[string]bool{}, map[string]bool{}
	for _, m := range members {
		if m.EntityType == "service" {
			callers[m.Namespace+"/"+m.Name] = true
			memberSvc[m.Namespace+"/"+m.Name] = true
		}
	}
	kinds := map[string]string{}
	for _, n := range topo.Nodes {
		kinds[n.Id] = n.Type
	}
	best := map[string]apm.TopologyEdge{}
	for _, e := range topo.Edges {
		if !callers[e.Source] || memberSvc[e.Target] || e.Source == e.Target {
			continue
		}
		if cur, ok := best[e.Target]; !ok || e.CallCount > cur.CallCount {
			best[e.Target] = e
		}
	}
	out := make([]dependencyTarget, 0, len(best))
	for target, e := range best {
		kind := kinds[target]
		if kind == "" {
			kind = "service"
		}
		out = append(out, dependencyTarget{edge: e, kind: kind})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].edge.CallCount != out[j].edge.CallCount {
			return out[i].edge.CallCount > out[j].edge.CallCount
		}
		return out[i].edge.Target < out[j].edge.Target
	})
	if len(out) > maxDependencyLanes {
		out = out[:maxDependencyLanes]
	}
	return out
}

// dependencyEntity 下游对应的实体：服务为 命名空间/service/名字，数据库与外部为集群级 database / external
func dependencyEntity(t dependencyTarget) model.ChainEntity {
	if t.kind == "service" {
		ns, name, ok := strings.Cut(t.edge.Target, "/")
		if !ok {
			ns, name = "", t.edge.Target
		}
		return model.ChainEntity{Key: aiops.EntityKey(ns, "service", name), Kind: "service", Namespace: ns, Name: name}
	}
	return model.ChainEntity{Key: aiops.EntityKey("", t.kind, t.edge.Target), Kind: t.kind, Name: t.edge.Target}
}

// edgeSeries 快照里一条调用关系的每分钟 P95
func edgeSeries(snap *cluster.ClusterSnapshot, source, target string) ([]point, bool) {
	if snap == nil || snap.OTel == nil {
		return nil, false
	}
	for _, ts := range snap.OTel.APMEdgeSeries {
		if ts.Source != source || ts.Target != target {
			continue
		}
		pts := make([]point, 0, len(ts.Points))
		for _, p := range ts.Points {
			pts = append(pts, point{p.Timestamp, p.P95Ms})
		}
		return pts, true
	}
	return nil, false
}

// dependencyLanes 依赖各一行：画调用这个下游的 P95。下游不是事件成员、没有异常信号，所以没有起点，曲线只供对照
func dependencyLanes(members []aiops.IncidentMember, snap *cluster.ClusterSnapshot, n int, index func(time.Time) *int, times []time.Time, oldest, to time.Time) []model.ChainLane {
	if snap == nil || snap.OTel == nil {
		return nil
	}
	var out []model.ChainLane
	for _, t := range dependencyTargets(members, snap.OTel.APMTopology) {
		entity := dependencyEntity(t)
		lane := model.ChainLane{
			Key: "lane-dep-" + entity.Key, Type: "dependency", Entity: entity, Via: t.edge.Source,
			Values: make([]*float64, n), Role: model.ChainRoleContext, Marks: []model.ChainMark{}, Status: "ok",
		}
		points, ok := edgeSeries(snap, t.edge.Source, t.edge.Target)
		switch {
		case !ok:
			lane.Status, lane.Reason = "unavailable", model.ChainReasonNoSeries
		case oldest.IsZero() || to.Before(oldest):
			lane.Status, lane.Reason = "unavailable", model.ChainReasonOutOfWindow
		default:
			lane.Metric = &model.ChainMetric{Key: model.ChainMetricDependencyP95, Unit: "ms"}
			for _, p := range points {
				if i := index(p.at); i != nil {
					v := p.v
					if old := lane.Values[*i]; old == nil || v > *old {
						lane.Values[*i] = &v
					}
				}
			}
		}
		lane.Current = currentOf(&lane, times)
		lane.Note = noteOf(&lane)
		out = append(out, lane)
	}
	return out
}

// dependencyNow 依赖行的证据：这条调用现在（服务拓扑的 15 分钟窗口）的请求量、错误率、P95
func dependencyNow(snap *cluster.ClusterSnapshot, lane *model.ChainLane) *model.EvidenceSection {
	if snap.OTel == nil || snap.OTel.APMTopology == nil {
		return nil
	}
	target := lane.Entity.Name
	if lane.Entity.Kind == "service" {
		target = lane.Entity.Namespace + "/" + lane.Entity.Name
	}
	for _, e := range snap.OTel.APMTopology.Edges {
		if e.Source != lane.Via || e.Target != target {
			continue
		}
		sec := kv(insight.CodeEvidenceDependencyNow)
		sec.Title = model.NewPhrase(insight.CodeEvidenceDependencyNow, map[string]any{"via": lane.Via})
		rps, p95, errPct := e.RPS, e.P95Ms, e.ErrorRate*100
		sec.Rows = append(sec.Rows,
			model.EvidenceRow{Label: model.NewPhrase(insight.CodeKVRPS, nil), Value: &rps, Unit: "rps", Tone: model.ToneOK},
			model.EvidenceRow{Label: model.NewPhrase(insight.CodeKVErrorRate, nil), Value: &errPct, Unit: "percent", Tone: model.ToneOK},
			model.EvidenceRow{Label: model.NewPhrase(insight.CodeKVP95, nil), Value: &p95, Unit: "ms", Tone: model.ToneOK},
		)
		return &sec
	}
	return nil
}

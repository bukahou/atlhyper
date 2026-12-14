package chain

import (
	"sort"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/callgraph"
	"AtlHyper/atlhyper_master_v2/insight"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// maxDependencyLanes 依赖行最多几行（按调用次数取最多的）：下游很多时只看最忙的几个
const maxDependencyLanes = 5

// dependencyTarget 一个下游与调用它最多的那个服务成员（合成的调用边，callgraph）
type dependencyTarget struct {
	edge callgraph.Edge
}

// dependencyTargets 事件里的服务成员调用的下游（合成的调用边：调用方记的为准，被调方没起来时也在）：下游本身已是事件成员的不算；
// 几个成员调同一个下游时取调用次数最多的那条；按调用次数从多到少，最多 maxDependencyLanes 个
func dependencyTargets(members []aiops.IncidentMember, g *callgraph.Graph) []dependencyTarget {
	if g == nil {
		return nil
	}
	callers, memberSvc := map[string]bool{}, map[string]bool{}
	for _, m := range members {
		if m.EntityType == "service" {
			callers[m.Namespace+"/"+m.Name] = true
			memberSvc[m.Namespace+"/"+m.Name] = true
		}
	}
	best := map[string]callgraph.Edge{}
	for _, e := range g.Edges {
		if !callers[e.Source] || memberSvc[e.Target] || e.Source == e.Target {
			continue
		}
		if cur, ok := best[e.Target]; !ok || e.Calls > cur.Calls {
			best[e.Target] = e
		}
	}
	out := make([]dependencyTarget, 0, len(best))
	for _, e := range best {
		out = append(out, dependencyTarget{edge: e})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].edge.Calls != out[j].edge.Calls {
			return out[i].edge.Calls > out[j].edge.Calls
		}
		return out[i].edge.Target < out[j].edge.Target
	})
	if len(out) > maxDependencyLanes {
		out = out[:maxDependencyLanes]
	}
	return out
}

// dependencyEntity 下游对应的实体：服务为 命名空间/service/名字，数据库为集群级 database
func dependencyEntity(t dependencyTarget) model.ChainEntity {
	if t.edge.Kind == callgraph.KindService {
		ns, name := t.edge.TargetNamespace, t.edge.TargetName
		return model.ChainEntity{Key: aiops.EntityKey(ns, "service", name), Kind: "service", Namespace: ns, Name: name, Present: true}
	}
	return model.ChainEntity{Key: aiops.EntityKey("", t.edge.Kind, t.edge.Target), Kind: t.edge.Kind, Name: t.edge.Target, Present: true}
}

// dependencyLanes 依赖各一行（按快照里现在的调用关系先列出来）：曲线由 WithHistory 按事件的时间轴另取，并按那一段的调用关系重新挑。
// 下游不是事件成员、没有异常信号，所以没有起点，曲线只供对照
func dependencyLanes(members []aiops.IncidentMember, snap *cluster.ClusterSnapshot, n int, times []time.Time) []model.ChainLane {
	if snap == nil || snap.OTel == nil {
		return nil
	}
	var out []model.ChainLane
	for _, t := range dependencyTargets(members, callgraph.Build(snap, snap.OTel.APMTopology)) {
		entity := dependencyEntity(t)
		lane := model.ChainLane{
			Key: "lane-dep-" + entity.Key, Type: "dependency", Entity: entity, Via: t.edge.Source,
			Values: make([]*float64, n), Role: model.ChainRoleContext, Marks: []model.ChainMark{},
			Status: "unavailable", Reason: model.ChainReasonNoHistory,
		}
		lane.Current = currentOf(&lane, times)
		lane.Note = noteOf(&lane)
		out = append(out, lane)
	}
	return out
}

// dependencyNow 依赖行的证据：这条调用现在（服务拓扑的 15 分钟窗口）的请求量、错误率、P95（按 Basis 那一方的记录），
// 被调方自己记的另两行，两边对不上或只有被调方的记录时一行说明；色调由 callgraph.Edge.Tone 按错误率与对不上给
func dependencyNow(snap *cluster.ClusterSnapshot, lane *model.ChainLane) *model.EvidenceSection {
	if snap.OTel == nil || snap.OTel.APMTopology == nil {
		return nil
	}
	target := lane.Entity.Name
	if lane.Entity.Kind == "service" {
		target = lane.Entity.Namespace + "/" + lane.Entity.Name
	}
	for _, e := range callgraph.Build(snap, snap.OTel.APMTopology).Edges {
		if e.Source != lane.Via || e.Target != target {
			continue
		}
		sec := kv(insight.CodeEvidenceDependencyNow)
		sec.Title = model.NewPhrase(insight.CodeEvidenceDependencyNow, map[string]any{"via": lane.Via})
		rps, p95, errPct := e.RPS, e.P95Ms, e.ErrorRate*100
		sec.Rows = append(sec.Rows,
			model.EvidenceRow{Label: model.NewPhrase(insight.CodeKVRPS, nil), Value: &rps, Unit: "rps", Tone: model.ToneOK},
			model.EvidenceRow{Label: model.NewPhrase(insight.CodeKVErrorRate, nil), Value: &errPct, Unit: "percent", Tone: e.Tone()},
			model.EvidenceRow{Label: model.NewPhrase(insight.CodeKVP95, nil), Value: &p95, Unit: "ms", Tone: model.ToneOK},
		)
		switch {
		case e.Callee != nil && e.Callee.Calls > 0:
			cErr, cP95 := e.Callee.ErrorRate*100, e.Callee.P95Ms
			sec.Rows = append(sec.Rows,
				model.EvidenceRow{Label: model.NewPhrase(insight.CodeKVCalleeErrorRate, nil), Value: &cErr, Unit: "percent", Tone: model.ToneOK},
				model.EvidenceRow{Label: model.NewPhrase(insight.CodeKVCalleeP95, nil), Value: &cP95, Unit: "ms", Tone: model.ToneOK},
			)
		case e.Callee != nil:
			sec.Rows = append(sec.Rows, model.EvidenceRow{Label: model.NewPhrase(insight.CodeEvidenceCalleeNoRecord, nil), Tone: model.ToneOK})
		}
		if code := callNoteCode(e); code != "" {
			tone := model.ToneWarn
			if e.Basis == model.CallBasisCallee {
				tone = model.ToneUnknown
			}
			sec.Rows = append(sec.Rows, model.EvidenceRow{Label: model.NewPhrase(code, nil), Tone: tone})
		}
		return &sec
	}
	return nil
}

// callNoteCode 一条调用的说明：两边对不上的说法，或只有被调方的记录；都没有为空串
func callNoteCode(e callgraph.Edge) string {
	switch {
	case e.Mismatch == model.CallMismatchNotReached:
		return insight.CodeEvidenceCallNotReached
	case e.Mismatch == model.CallMismatchResponseLost:
		return insight.CodeEvidenceCallResponseLost
	case e.Basis == model.CallBasisCallee:
		return insight.CodeEvidenceCallBasisCallee
	}
	return ""
}

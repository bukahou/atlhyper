package chain

import (
	"sort"
	"time"

	"AtlHyper/atlhyper_master/services/callgraph"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/phrases"
	"AtlHyper/model_v3/apm"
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
	memberIDs := aiops.ServiceNodeIDSet{} // 调用边两端的 Id 带环境；成员的键带环境时只认那个环境
	for _, m := range members {
		if m.EntityType == "service" {
			memberIDs.AddKey(m.EntityKey)
		}
	}
	best := map[string]callgraph.Edge{}
	for _, e := range g.Edges {
		if !memberIDs.Has(e.Source) || memberIDs.Has(e.Target) || e.Source == e.Target {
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

// dependencyEntity 下游对应的实体：服务为带环境的服务实体键（名字与环境分开给），数据库为集群级 database
func dependencyEntity(t dependencyTarget) model.ChainEntity {
	if t.edge.Kind == callgraph.KindService {
		ns, name, env := t.edge.TargetNamespace, t.edge.TargetName, t.edge.TargetEnv
		return model.ChainEntity{Key: aiops.ServiceKey(ns, name, env), Kind: "service", Namespace: ns, Name: name, Environment: env, Present: true}
	}
	return model.ChainEntity{Key: aiops.EntityKey("", t.edge.Kind, t.edge.Target), Kind: t.edge.Kind, Name: t.edge.Target, Present: true}
}

// dependencyLane 一个下游的依赖行（还没有曲线）：via 是调用方的节点 Id，显示用的名字与环境由它拆出
func dependencyLane(entity model.ChainEntity, via string, n int) model.ChainLane {
	lane := model.ChainLane{
		Key: "lane-dep-" + entity.Key, Type: "dependency", Entity: entity, Via: via,
		Values: make([]*float64, n), Role: model.ChainRoleContext, Marks: []model.ChainMark{}, Status: "unavailable",
	}
	if _, name, env, ok := apm.ParseServiceNodeID(via); ok {
		lane.ViaName, lane.ViaEnvironment = name, env
	} else {
		lane.ViaName = via
	}
	return lane
}

// dependencyNodeID 依赖行的下游在调用边里的 Id（服务为 apm.ServiceNodeID，数据库为名字本身）
func dependencyNodeID(e model.ChainEntity) string {
	if e.Kind == "service" {
		return apm.ServiceNodeID(e.Namespace, e.Name, e.Environment)
	}
	return e.Name
}

// dependencyLanes 依赖各一行（按快照里现在的调用关系先列出来）：曲线由 WithHistory 按事件的时间轴另取，并按那一段的调用关系重新挑。
// 下游不是事件成员、没有异常信号，所以没有起点，曲线只供对照
func dependencyLanes(members []aiops.IncidentMember, snap *cluster.ClusterSnapshot, n int, times []time.Time) []model.ChainLane {
	if snap == nil || snap.OTel == nil {
		return nil
	}
	var out []model.ChainLane
	for _, t := range dependencyTargets(members, callgraph.Build(snap, snap.OTel.APMTopology)) {
		lane := dependencyLane(dependencyEntity(t), t.edge.Source, n)
		lane.Reason = model.ChainReasonNoHistory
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
	target := dependencyNodeID(lane.Entity)
	for _, e := range callgraph.Build(snap, snap.OTel.APMTopology).Edges {
		if e.Source != lane.Via || e.Target != target {
			continue
		}
		sec := kv(phrases.CodeEvidenceDependencyNow)
		sec.Title = model.NewPhrase(phrases.CodeEvidenceDependencyNow, map[string]any{"via": lane.ViaName, "viaEnv": lane.ViaEnvironment})
		rps, p95, errPct := e.RPS, e.P95Ms, e.ErrorRate*100
		sec.Rows = append(sec.Rows,
			model.EvidenceRow{Label: model.NewPhrase(phrases.CodeKVRPS, nil), Value: &rps, Unit: "rps", Tone: model.ToneOK},
			model.EvidenceRow{Label: model.NewPhrase(phrases.CodeKVErrorRate, nil), Value: &errPct, Unit: "percent", Tone: e.Tone()},
			model.EvidenceRow{Label: model.NewPhrase(phrases.CodeKVP95, nil), Value: &p95, Unit: "ms", Tone: model.ToneOK},
		)
		switch {
		case e.Callee != nil && e.Callee.Calls > 0:
			cErr, cP95 := e.Callee.ErrorRate*100, e.Callee.P95Ms
			sec.Rows = append(sec.Rows,
				model.EvidenceRow{Label: model.NewPhrase(phrases.CodeKVCalleeErrorRate, nil), Value: &cErr, Unit: "percent", Tone: model.ToneOK},
				model.EvidenceRow{Label: model.NewPhrase(phrases.CodeKVCalleeP95, nil), Value: &cP95, Unit: "ms", Tone: model.ToneOK},
			)
		case e.Callee != nil:
			sec.Rows = append(sec.Rows, model.EvidenceRow{Label: model.NewPhrase(phrases.CodeEvidenceCalleeNoRecord, nil), Tone: model.ToneOK})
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
		return phrases.CodeEvidenceCallNotReached
	case e.Mismatch == model.CallMismatchResponseLost:
		return phrases.CodeEvidenceCallResponseLost
	case e.Basis == model.CallBasisCallee:
		return phrases.CodeEvidenceCallBasisCallee
	}
	return ""
}

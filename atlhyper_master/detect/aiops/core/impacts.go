// atlhyper_master_v2/aiops/core/impacts.go
// 被连带对象在引擎里的一环：每轮拓扑归并之后，对没有归到别人下面的每一起，沿依赖图反向找这一轮被连带、自己没开事件的对象，
// 经事件的写入队列落库，多了对象时发给订阅者（通知在源头那条的影响范围里写上）
package core

import (
	"context"

	"AtlHyper/atlhyper_master/detect/aiops/grouping"
	"AtlHyper/atlhyper_master/detect/aiops/impact"
	"AtlHyper/atlhyper_master/detect/aiops/incident"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
	"time"
)

// linkRound 一轮拓扑归并用到的：归并用的依赖图、候选与结果（被连带对象接着用）
type linkRound struct {
	graph      *aiops.DependencyGraph
	candidates []grouping.Candidate
	links      map[string]grouping.Link
}

// updateImpacts 本轮被连带的对象：只用快照里已有的数与已经读到的探测结果
func (e *engine) updateImpacts(clusterID string, snap *cluster.ClusterSnapshot, round *linkRound, now time.Time) {
	if round == nil || e.incidentStore == nil || e.impacts == nil {
		return
	}
	groups, owned := impact.GroupsOf(round.candidates, round.links)
	var probes map[string]int
	probesOK := false
	if e.probes != nil {
		probes, probesOK = e.probes.RecentProbeFailures(clusterID, impact.ProbeMaxAge)
	}
	ev := impact.EvidenceFrom(snap, probes, probesOK)
	ids := make([]string, len(groups))
	for i, g := range groups {
		ids[i] = g.IncidentID
	}
	res := e.impacts.Observe(clusterID, ids, ev.Checked(), impact.Find(round.graph, groups, owned, ev), now)
	if len(res.Impacts) > 0 || len(res.Checks) > 0 {
		checks := make([]incident.ImpactCheck, len(res.Checks))
		for i, c := range res.Checks {
			checks[i] = incident.ImpactCheck{IncidentID: c.IncidentID, Source: c.Source, At: c.At}
		}
		e.incidentStore.ApplyImpacts(e.bgCtx, res.Impacts, checks)
	}
	for _, update := range res.Changed {
		for _, fn := range e.impactSubscribers {
			fn(update)
		}
	}
	// 被连带的对象比上一轮多了（含对外的探测失败）：算开立之后的新依据
	if e.sm != nil {
		for _, id := range res.Grown {
			e.sm.NoteNewEvidence(clusterID, id)
		}
	}
}

// SetProbeFailures 见 aiops.Engine
func (e *engine) SetProbeFailures(src aiops.ProbeFailureSource) { e.probes = src }

// SubscribeImpacts 见 aiops.Engine（须在 Start 之前调用）
func (e *engine) SubscribeImpacts(fn func(aiops.IncidentAffectedUpdate)) {
	if fn != nil {
		e.impactSubscribers = append(e.impactSubscribers, fn)
	}
}

// IncidentImpacts 见 aiops.Engine
func (e *engine) IncidentImpacts(ctx context.Context, incidentID string) []aiops.IncidentAffected {
	if e.incidentStore == nil {
		return nil
	}
	impacts, _ := e.incidentStore.IncidentImpacts(ctx, incidentID)
	return impacts
}

// ActiveImpactOwners 见 aiops.Engine
func (e *engine) ActiveImpactOwners(ctx context.Context, clusterID string) map[string]string {
	if e.incidentStore == nil {
		return map[string]string{}
	}
	return e.incidentStore.ActiveImpactOwners(ctx, clusterID)
}

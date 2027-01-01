// atlhyper_master_v2/aiops/core/k8s_events.go
// 开事件时存成员的 K8s 事件在引擎里的一环：每轮拓扑归并之后，对这一轮还在警告 / 事件中的每一起（与归并同一份候选），
// 从快照取成员对象的 K8s 事件记下来（只认这一轮真采到的），经事件的写入队列落库
package core

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/detect/aiops/k8sevents"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/cluster"
)

// recordK8sEvents 本轮成员的 K8s 事件。K8s 事件这一类这一轮不是采到的（沿用上一轮、没采到、Agent 停推）时整轮不记
func (e *engine) recordK8sEvents(clusterID string, snap *cluster.ClusterSnapshot, round *linkRound, now time.Time) {
	if round == nil || snap == nil || e.incidentStore == nil || e.k8sEvents == nil {
		return
	}
	if snap.CollectionOf(cluster.StaleKindEvents, now).State != cluster.CollectionCollected {
		return
	}
	groups := make([]k8sevents.Group, 0, len(round.candidates))
	for _, c := range round.candidates {
		groups = append(groups, k8sevents.Group{IncidentID: c.IncidentID, Objects: k8sevents.ObjectsOf(snap, c.SubjectKey, c.Members)})
	}
	if rows := e.k8sEvents.Observe(clusterID, groups, snap.Events, e.testTools); len(rows) > 0 {
		e.incidentStore.ApplyK8sEvents(e.bgCtx, rows)
	}
}

// IncidentsHavingTimeline 见 aiops.Engine
func (e *engine) IncidentsHavingTimeline(ctx context.Context, incidentIDs []string, eventType string) (map[string]bool, error) {
	if e.incidentStore == nil {
		return map[string]bool{}, nil
	}
	return e.incidentStore.HavingTimeline(ctx, incidentIDs, eventType)
}

// IncidentK8sEvents 见 aiops.Engine
func (e *engine) IncidentK8sEvents(ctx context.Context, incidentID string) []aiops.IncidentK8sEvent {
	if e.incidentStore == nil {
		return nil
	}
	return e.incidentStore.IncidentK8sEvents(ctx, incidentID)
}

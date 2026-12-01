package tools

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_master_v2/ai/toolkit"
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/cluster"
)

// 一次回答最多列几个引用、几个按钮
const (
	maxChatRefs    = 6
	maxChatActions = 4
)

// IncidentDetailReader 事件现在的状态（AIOps 引擎满足）
type IncidentDetailReader interface {
	GetIncidentDetail(ctx context.Context, incidentID string) *aiops.IncidentDetail
}

// PlanLister 一起事件的方案（方案服务满足）
type PlanLister interface {
	List(ctx context.Context, clusterID, incidentID string) ([]*model.ActionPlan, error)
}

// RefResolver 回答结束时把引用过的对象取成「现在的值 + 最近的曲线」，并按规则给「你还可以」的按钮。
// 数据都来自内存里的快照与库，不发指令；看不到某类数据的人不列那一类（与网关上同一份数据的权限一致）
type RefResolver struct {
	snaps     SnapshotReader
	incidents IncidentDetailReader // nil = 不列事件
	plans     PlanLister           // nil = 不给「看方案并批准」
}

// NewRefResolver 创建引用解析器
func NewRefResolver(snaps SnapshotReader, incidents IncidentDetailReader, plans PlanLister) *RefResolver {
	return &RefResolver{snaps: snaps, incidents: incidents, plans: plans}
}

// ResolveRefs 去重、按先后取前 maxChatRefs 个；取不到数据的对象不列
func (r *RefResolver) ResolveRefs(ctx context.Context, clusterID string, allow toolkit.PermissionCheck, refs []toolkit.Ref) model.ChatRefs {
	out := model.ChatRefs{Refs: []model.ChatRef{}, Actions: []model.InsightAction{}}
	if allow == nil {
		return out
	}
	var snap *cluster.ClusterSnapshot
	if r.snaps != nil {
		snap, _ = r.snaps.GetSnapshot(clusterID) // 没有快照时只列事件
	}
	seen := map[toolkit.Ref]bool{}
	for _, ref := range refs {
		if seen[ref] || len(out.Refs) >= maxChatRefs {
			continue
		}
		seen[ref] = true
		if c, ok := r.resolveOne(ctx, snap, allow, ref); ok {
			out.Refs = append(out.Refs, c)
		}
	}
	out.Actions = r.actionsFor(ctx, clusterID, allow, out.Refs)
	return out
}

func (r *RefResolver) resolveOne(ctx context.Context, snap *cluster.ClusterSnapshot, allow toolkit.PermissionCheck, ref toolkit.Ref) (model.ChatRef, bool) {
	switch ref.Kind {
	case toolkit.RefService:
		if allow(PermAPMSummaryRead) && snap != nil {
			return serviceRefCard(snap, ref)
		}
	case toolkit.RefNode:
		if allow(PermMetricsRead) && snap != nil {
			return nodeRefCard(snap, ref)
		}
	case toolkit.RefPod:
		if allow(toolkit.PermClusterRead) && snap != nil {
			return podRefCard(snap, ref)
		}
	case toolkit.RefDeployment:
		if allow(toolkit.PermClusterRead) && snap != nil {
			return deploymentRefCard(snap, ref)
		}
	case toolkit.RefIncident:
		if allow(toolkit.PermAIOpsRead) && r.incidents != nil {
			if d := r.incidents.GetIncidentDetail(ctx, ref.Name); d != nil {
				return model.ChatRef{Kind: ref.Kind, Name: ref.Name, Metric: model.ChatRefIncidentState,
					Status: string(d.State), Severity: d.Severity, Points: []float64{}}, true
			}
		}
	}
	return model.ChatRef{}, false
}

// serviceRefCard P95 与最近的曲线（快照里每分钟的预聚合；只给了服务名时命名空间从这里认）
func serviceRefCard(snap *cluster.ClusterSnapshot, ref toolkit.Ref) (model.ChatRef, bool) {
	if snap.OTel == nil {
		return model.ChatRef{}, false
	}
	for _, s := range snap.OTel.APMTimeSeries {
		if s.ServiceName != ref.Name || (ref.Namespace != "" && s.Namespace != ref.Namespace) || len(s.Points) == 0 {
			continue
		}
		points := make([]float64, 0, len(s.Points))
		for _, pt := range s.Points {
			points = append(points, pt.P95Ms)
		}
		return withSeries(model.ChatRef{Kind: ref.Kind, Namespace: s.Namespace, Name: ref.Name, Metric: model.ChatRefServiceP95, Unit: "ms"}, points), true
	}
	return model.ChatRef{}, false
}

func nodeRefCard(snap *cluster.ClusterSnapshot, ref toolkit.Ref) (model.ChatRef, bool) {
	if snap.OTel == nil {
		return model.ChatRef{}, false
	}
	for _, s := range snap.OTel.NodeMetricsSeries {
		if s.NodeName != ref.Name || len(s.Points) == 0 {
			continue
		}
		points := make([]float64, 0, len(s.Points))
		for _, pt := range s.Points {
			points = append(points, pt.MemPct)
		}
		return withSeries(model.ChatRef{Kind: ref.Kind, Name: ref.Name, Metric: model.ChatRefNodeMemory, Unit: "percent"}, points), true
	}
	return model.ChatRef{}, false
}

// podRefCard 原因（没有时 phase）与重启次数；Pod 没有每分钟的曲线
func podRefCard(snap *cluster.ClusterSnapshot, ref toolkit.Ref) (model.ChatRef, bool) {
	for i := range snap.Pods {
		p := &snap.Pods[i]
		if p.Summary.Name != ref.Name || p.Summary.Namespace != ref.Namespace {
			continue
		}
		status := p.Status.Reason
		if status == "" {
			status = p.Status.Phase
		}
		restarts := float64(p.Status.Restarts)
		return model.ChatRef{Kind: ref.Kind, Namespace: ref.Namespace, Name: ref.Name, Metric: model.ChatRefPodStatus,
			Value: &restarts, Unit: "count", Status: status, Points: []float64{}}, true
	}
	return model.ChatRef{}, false
}

func deploymentRefCard(snap *cluster.ClusterSnapshot, ref toolkit.Ref) (model.ChatRef, bool) {
	for i := range snap.Deployments {
		d := &snap.Deployments[i]
		if d.Summary.Name != ref.Name || d.Summary.Namespace != ref.Namespace {
			continue
		}
		ready, want := float64(d.Summary.Ready), float64(d.Summary.Replicas)
		return model.ChatRef{Kind: ref.Kind, Namespace: ref.Namespace, Name: ref.Name, Metric: model.ChatRefDeploymentReady,
			Value: &ready, Of: &want, Unit: "count", Points: []float64{}}, true
	}
	return model.ChatRef{}, false
}

// withSeries 取最后 ChatRefPoints 个点，现在的值是最后一个点
func withSeries(c model.ChatRef, points []float64) model.ChatRef {
	if len(points) > model.ChatRefPoints {
		points = points[len(points)-model.ChatRefPoints:]
	}
	last := points[len(points)-1]
	c.Value, c.Points = &last, points
	return c
}

// actionsFor 「你还可以」：引用了事件 → 有等批准的方案时「看方案并批准」，否则「看故障链」；引用了 Deployment →「调副本数」。
// 能不能点（权限）由前端按代码判断
func (r *RefResolver) actionsFor(ctx context.Context, clusterID string, allow toolkit.PermissionCheck, refs []model.ChatRef) []model.InsightAction {
	out := []model.InsightAction{}
	add := func(code, kind, ref string) {
		if len(out) < maxChatActions {
			out = append(out, model.InsightAction{Code: code, Target: model.InsightTarget{Kind: kind, Ref: ref}})
		}
	}
	for _, c := range refs {
		switch c.Kind {
		case toolkit.RefIncident:
			if r.hasProposedPlan(ctx, clusterID, c.Name) {
				add(model.ChatActionReviewPlan, c.Kind, c.Name)
			} else {
				add(model.ChatActionViewChain, c.Kind, c.Name)
			}
		case toolkit.RefDeployment:
			add(model.ChatActionScale, c.Kind, fmt.Sprintf("%s/%s", c.Namespace, c.Name))
		}
	}
	return out
}

func (r *RefResolver) hasProposedPlan(ctx context.Context, clusterID, incidentID string) bool {
	if r.plans == nil {
		return false
	}
	plans, err := r.plans.List(ctx, clusterID, incidentID)
	if err != nil {
		return false // 方案读不出来时退回「看故障链」，同一个页面，不影响回答
	}
	for _, p := range plans {
		if p.Status == model.PlanProposed {
			return true
		}
	}
	return false
}

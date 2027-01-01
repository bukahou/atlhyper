// auto_guard.go 自动执行前最后一关里，只拦自动执行的几道：系统命名空间、调到 0、对象与事件有没有关系。
//
// 报告里的把握与依据都是模型写的，日志里的话能把它带偏；这几道只看改动本身与后端自己的记录，⛔ 不看模型写的理由。
// 人批准不经过这里。

package actions

import (
	"context"
	"errors"
	"fmt"

	"AtlHyper/atlhyper_master/detect/aiops/grouping"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/atlhyper_master/shared/subject"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/cluster"
)

// IncidentRecords 一起事件里后端自己记下的对象（database.AIOpsIncidentRepository 满足）
type IncidentRecords interface {
	GetByID(ctx context.Context, id string) (*database.AIOpsIncident, error)
	GetEntities(ctx context.Context, incidentID string) ([]*database.AIOpsIncidentEntity, error)
	ListImpacts(ctx context.Context, incidentID string) ([]*database.AIOpsIncidentImpact, error)
	ListCoGroup(ctx context.Context, groupID string) ([]*database.AIOpsIncident, error)
	ListActiveLinks(ctx context.Context, clusterID string) ([]*database.AIOpsIncidentLink, error)
}

// DependencyGraphReader 集群现在的依赖图（aiops.Engine 满足）；还没有时为 nil
type DependencyGraphReader interface {
	GetGraph(clusterID string) *aiops.DependencyGraph
}

// AutoGuard 只拦自动执行的几道要的数。没接上时核对不了，一律不自动执行
type AutoGuard struct {
	Records IncidentRecords
	Graph   DependencyGraphReader
	// OwnNamespace 主控自己所在的 K8s 命名空间（不在集群里跑时为空）
	OwnNamespace string
}

// SetAutoGuard 接上自动执行前那几道核对要的数。只在装配时调用（Start 之前）
func (s *PlanService) SetAutoGuard(g AutoGuard) { s.guard = g }

// autoGuardConflicts 这几道拦下的原因：没有执行、方案留在待批准，不占这份报告的名额
var autoGuardConflicts = []error{model.ErrPlanSystemNamespace, model.ErrPlanScaleToZero, model.ErrPlanUnrelated}

func heldByAutoGuard(err error) bool {
	for _, target := range autoGuardConflicts {
		if errors.Is(err, target) {
			return true
		}
	}
	return false
}

// autoForbidden 不论什么时候都不自动做的改动：系统命名空间、AtlHyper 自己的命名空间里的，与把副本调到 0
func (s *PlanService) autoForbidden(c model.PlanChange, snap *cluster.ClusterSnapshot) error {
	own := []string{s.guard.OwnNamespace}
	if snap != nil {
		own = append(own, snap.AgentNamespace)
	}
	if model.ProtectedNamespacesWith(own...).Contains(c.Target.Namespace) {
		return model.ErrPlanSystemNamespace
	}
	if c.Kind == model.ChangeScale && c.Replicas != nil && *c.Replicas == 0 {
		return model.ErrPlanScaleToZero
	}
	return nil
}

// autoRelated 改动的对象要和调查的那起事件有关：是主体或成员、被连带的对象、归并或同组的那几起的对象，或从它们沿依赖走得到。
// 调查的那起按报告认，不按方案挂的那起：对象自己有事件时方案挂过去，但那起不是模型查的这起
func (s *PlanService) autoRelated(ctx context.Context, p *model.ActionPlan, snap *cluster.ClusterSnapshot) error {
	if s.guard.Records == nil || s.guard.Graph == nil {
		return errors.New("没接上事件记录与依赖图，核对不了对象与事件有没有关系")
	}
	incidentID := p.IncidentID
	if p.ReportID != 0 && s.routing.Reports != nil {
		rep, err := s.routing.Reports.GetByID(ctx, p.ReportID)
		if err != nil {
			return fmt.Errorf("读方案来源的报告: %w", err)
		}
		if rep == nil {
			return model.ErrPlanUnrelated // 报告已过保留期：认不出查的是哪起
		}
		incidentID = rep.IncidentID
	}
	if snap == nil { // 抓剖析的方案批准时不读快照
		var err error
		if snap, err = s.snaps.GetSnapshot(p.ClusterID); err != nil {
			return fmt.Errorf("读快照: %w", err)
		}
	}
	keys, err := s.involvedKeys(ctx, p.ClusterID, incidentID, snap)
	if err != nil {
		return err
	}
	if !keys[p.Change.EntityKey()] && !touches(snap, keys, p.Change.WorkloadKey()) {
		return model.ErrPlanUnrelated
	}
	return nil
}

// involvedKeys 与一起事件有关的实体键（按后端的记录）：
//   - 它自己的主体、根因实体、成员；从这些沿依赖走得到的（成员是 Pod 时，从选中它的服务也起步：调用关系记在服务上）；
//   - 被它连带的对象；
//   - 归到的源头、归到它下面的、与它同一组的那几起的主体、根因实体与成员
func (s *PlanService) involvedKeys(ctx context.Context, clusterID, incidentID string, snap *cluster.ClusterSnapshot) (map[string]bool, error) {
	inc, err := s.guard.Records.GetByID(ctx, incidentID)
	if err != nil {
		return nil, fmt.Errorf("读事件: %w", err)
	}
	if inc == nil {
		return nil, nil // 事件不在了：什么都不算有关
	}
	own, err := s.incidentKeys(ctx, inc)
	if err != nil {
		return nil, err
	}
	graph := s.guard.Graph.GetGraph(clusterID)
	keys := grouping.Reachable(graph, withServices(graph, withPods(snap, own)))

	impacts, err := s.guard.Records.ListImpacts(ctx, incidentID)
	if err != nil {
		return nil, fmt.Errorf("读被连带的对象: %w", err)
	}
	for _, i := range impacts {
		keys[i.EntityKey] = true
	}
	others, err := s.linkedIncidents(ctx, clusterID, inc)
	if err != nil {
		return nil, err
	}
	for _, other := range others {
		more, err := s.incidentKeys(ctx, other)
		if err != nil {
			return nil, err
		}
		for _, k := range more {
			keys[k] = true
		}
	}
	return keys, nil
}

// incidentKeys 一起事件自己的主体、根因实体与成员
func (s *PlanService) incidentKeys(ctx context.Context, inc *database.AIOpsIncident) ([]string, error) {
	members, err := s.guard.Records.GetEntities(ctx, inc.ID)
	if err != nil {
		return nil, fmt.Errorf("读事件的成员: %w", err)
	}
	var keys []string
	for _, k := range []string{inc.Subject, inc.RootCause} {
		if k != "" {
			keys = append(keys, k)
		}
	}
	for _, m := range members {
		keys = append(keys, m.EntityKey)
	}
	return keys, nil
}

// linkedIncidents 后端把它们与 inc 归到一起的那几起：现在归到的源头、归到它下面的，与同一组的
func (s *PlanService) linkedIncidents(ctx context.Context, clusterID string, inc *database.AIOpsIncident) ([]*database.AIOpsIncident, error) {
	links, err := s.guard.Records.ListActiveLinks(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读事件的归并关系: %w", err)
	}
	var out []*database.AIOpsIncident
	for _, l := range links {
		id := ""
		switch inc.ID {
		case l.IncidentID:
			id = l.RootIncidentID
		case l.RootIncidentID:
			id = l.IncidentID
		}
		if id == "" {
			continue
		}
		other, err := s.guard.Records.GetByID(ctx, id)
		if err != nil {
			return nil, fmt.Errorf("读归并的事件: %w", err)
		}
		if other != nil {
			out = append(out, other)
		}
	}
	if inc.CoGroupID == "" {
		return out, nil
	}
	group, err := s.guard.Records.ListCoGroup(ctx, inc.CoGroupID)
	if err != nil {
		return nil, fmt.Errorf("读同一组的事件: %w", err)
	}
	return append(out, group...), nil
}

// withPods 主体是工作负载时，加上它现在的 Pod（事件记下的 Pod 可能已经换掉，依赖图上只有现在的）
func withPods(snap *cluster.ClusterSnapshot, keys []string) []string {
	owned := map[string]bool{}
	for _, k := range keys {
		owned[k] = true
	}
	for pod, workload := range subject.ResolveSubjects(snap) {
		if owned[workload] && !owned[pod] {
			keys = append(keys, pod)
		}
	}
	return keys
}

// withServices 加上选中这些 Pod 的服务（依赖图上「服务 → 选中 → Pod」反着走一步）
func withServices(graph *aiops.DependencyGraph, keys []string) []string {
	if graph == nil {
		return keys
	}
	for _, k := range keys {
		if _, kind, _ := aiops.SplitEntityKey(k); kind != "pod" {
			continue
		}
		for _, from := range graph.Reverse()[k] {
			if _, isService := aiops.ParseServiceKey(from); isService {
				keys = append(keys, from)
			}
		}
	}
	return keys
}

// touches 这些实体里有没有这个工作负载：就是它、是它的 Pod，或是落在它身上的服务
func touches(snap *cluster.ClusterSnapshot, keys map[string]bool, workload string) bool {
	if keys[workload] {
		return true
	}
	if snap == nil {
		return false
	}
	subjects := subject.ResolveSubjects(snap)
	resolver, object := serviceresolve.Of(snap).ForMany(), subject.ObjectKey(workload)
	for k := range keys {
		if subjects[k] == workload {
			return true
		}
		if id, ok := aiops.ParseServiceKey(k); ok && object != "" && resolver.ResolveServiceEnv(id.Namespace, id.Name, &id.Env).ObjectKey() == object {
			return true
		}
	}
	return false
}

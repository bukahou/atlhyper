package actions

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/serviceresolve"
	"AtlHyper/model_v3/cluster"
)

// 调查给的每条改动要指得到一条依据：那份报告「证实了的」判断里，有一条的实体就是改动的对象、或对得到它（它名下的 Pod、它背后的服务）。
// 只按结构化的实体键对，⛔ 不在判断的文字里找名字；没写实体键的、对不上的都算没有依据。
// 建方案时按那时的快照对好、存下来：之后 Pod 换过名字也还说得清当时凭的是哪一条。没有依据的不自动执行，人批准照常

// evidenceOf 这份报告里给这个改动当依据的判断；读不到报告时 ok = false（与「一条都没有」分开）
func (s *PlanService) evidenceOf(ctx context.Context, reportID int64, snap *cluster.ClusterSnapshot, c model.PlanChange) (list []model.PlanEvidence, ok bool) {
	if s.routing.Reports == nil {
		return nil, false
	}
	rep, err := s.routing.Reports.GetByID(ctx, reportID)
	if err != nil || rep == nil {
		log.Warn("读方案来源的报告失败，记不下这条改动的依据", "report", reportID, "err", err)
		return nil, false
	}
	list = []model.PlanEvidence{}
	if rep.Findings == "" {
		return list, true // 旧的文字报告：没有结构化的判断
	}
	var f model.InvestigationFindings
	if err := json.Unmarshal([]byte(rep.Findings), &f); err != nil {
		return list, true
	}
	about := aboutTarget(snap, c)
	for _, point := range f.Confirmed {
		if point.EntityKey != "" && strings.TrimSpace(point.Basis) != "" && about(point.EntityKey) {
			list = append(list, model.PlanEvidence{Key: point.Key, Statement: point.Statement, Basis: point.Basis, EntityKey: point.EntityKey})
		}
	}
	return list, true
}

// aboutTarget 一个实体键说的是不是改动的对象：就是它、它名下的 Pod、它背后的服务（链路服务按 K8s 落点反查，K8s Service 按选中的工作负载）。
// 没有快照时只认「就是它」
func aboutTarget(snap *cluster.ClusterSnapshot, c model.PlanChange) func(entityKey string) bool {
	t := c.Target
	if snap == nil {
		return func(key string) bool { return strings.EqualFold(key, c.EntityKey()) }
	}
	r := serviceresolve.Of(snap)
	traced := r.TracedIdentitiesOf(t.Namespace, t.Kind, t.Name)
	return func(key string) bool {
		if strings.EqualFold(key, c.EntityKey()) {
			return true
		}
		ns, entityType, name := aiops.SplitEntityKey(key)
		switch strings.ToLower(entityType) {
		case "pod":
			kind, workload := r.PodWorkload(ns, name)
			return ns == t.Namespace && kind == t.Kind && workload == t.Name
		case "service":
			if id, ok := aiops.ParseServiceKey(key); ok && slices.ContainsFunc(traced, func(i serviceresolve.TracedIdentity) bool { return sameService(i, id) }) {
				return true
			}
			return slices.Contains(r.WorkloadsBehind(ns, name), serviceresolve.WorkloadRef{Kind: t.Kind, Namespace: t.Namespace, Name: t.Name})
		}
		return false
	}
}

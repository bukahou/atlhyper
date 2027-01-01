// rightsize_view.go 读资源建议，与按建议提一份方案。

package capacity

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"AtlHyper/atlhyper_master/shared/model"
)

// Rightsizing 见 Capacity（从容量页生成的方案现取，状态随时在变）
func (s *Service) Rightsizing(ctx context.Context, clusterID string) (*model.CapacityRightsizing, error) {
	rs, err := s.loadRightsizing(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	if s.plans != nil {
		listing, err := s.plans.ListSourcePlans(ctx, clusterID, model.PlanSourceCapacity, model.CapacityPlansShown)
		if err != nil {
			return nil, fmt.Errorf("读方案: %w", err)
		}
		for _, p := range listing.Plans {
			rs.Plans = append(rs.Plans, *p)
		}
		// 某一项有没有没结束的方案：与 ProposeChange 去重同一判法（过了期限、对象已重建的不算，再提会另建）
		open, err := s.plans.OpenByTarget(ctx, clusterID, model.PlanSourceCapacity)
		if err != nil {
			return nil, fmt.Errorf("读没结束的方案: %w", err)
		}
		for i := range rs.Items {
			if rs.Items[i].Suggestion != nil {
				rs.Items[i].OpenPlanID = open[changeOf(rs.Items[i]).EntityKey()]
				rs.Items[i].PlanOpen = rs.Items[i].OpenPlanID != ""
			}
		}
	}
	return rs, nil
}

// loadRightsizing 还没算过时是空的结果（参数照给）；缓存的建议失效时给出原因（见 suggestionsUnavailable），
// 并且各项不给建议、不能生成方案（页面、证据、生成方案都经这里）。概览的「多申请的」合计按存下的建议算（loadRightsizingRecord）
func (s *Service) loadRightsizing(ctx context.Context, clusterID string) (*model.CapacityRightsizing, error) {
	out, err := s.loadRightsizingRecord(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	if out.SuggestionsUnavailable != nil {
		for i := range out.Items {
			out.Items[i].Suggestion, out.Items[i].Planable = nil, false
		}
	}
	return out, nil
}

// loadRightsizingRecord 库里存的结果，建议照旧留着；失效时只给原因
func (s *Service) loadRightsizingRecord(ctx context.Context, clusterID string) (*model.CapacityRightsizing, error) {
	r, err := s.repo.Get(ctx, clusterID, kindRightsizing, rightsizingKey)
	if err != nil {
		return nil, err
	}
	out := &model.CapacityRightsizing{Items: []model.RightsizingItem{}, Plans: []model.ActionPlan{}}
	if r != nil {
		rec := rightsizingRecord{CapacityRightsizing: *out}
		if err := json.Unmarshal([]byte(r.ResultJSON), &rec); err != nil {
			return nil, fmt.Errorf("解析申请与实际: %w", err)
		}
		out = &rec.CapacityRightsizing
		out.SuggestionsUnavailable = s.suggestionsUnavailable(r, &rec)
		out.Plans = []model.ActionPlan{}
	}
	out.Params = s.cfg.Params
	return out, nil
}

// ProposePlan 见 Capacity
func (s *Service) ProposePlan(ctx context.Context, clusterID string, w model.CapacityWorkload, actor string) (*model.ActionPlan, error) {
	if s.plans == nil {
		return nil, errors.New("方案服务没有接上")
	}
	rs, err := s.loadRightsizing(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	for _, it := range rs.Items {
		if !strings.EqualFold(it.Workload.Kind, w.Kind) || it.Workload.Namespace != w.Namespace || it.Workload.Name != w.Name {
			continue
		}
		if rs.SuggestionsUnavailable != nil {
			return nil, model.ErrCapacityStale
		}
		if it.Suggestion == nil {
			if it.LowerHeld != nil {
				return nil, model.ErrCapacityLowerUnproven // 只有估算：证明不了中间一直有读数
			}
			return nil, model.ErrCapacityNotFound
		}
		if !planable(it.Workload.Kind) {
			return nil, model.ErrCapacityNotPlanable
		}
		snap, err := s.snaps.GetSnapshot(clusterID)
		if err != nil {
			return nil, fmt.Errorf("%w: %v", model.ErrCapacityNoSnapshot, err)
		}
		if err := checkAgainstSnapshot(snap, it); err != nil {
			return nil, err
		}
		return s.plans.ProposeChange(ctx, clusterID, model.PlanSourceCapacity, changeOf(it), actor)
	}
	return nil, model.ErrCapacityNotFound
}

// changeOf 建议 → 方案的改动：调上限写 limits，其余写 requests（只写要改的那一项）
func changeOf(it model.RightsizingItem) model.PlanChange {
	sg := it.Suggestion
	c := model.PlanChange{Kind: model.ChangeSetResources, Container: sg.Container,
		Target: model.PlanTarget{Kind: it.Workload.Kind, Namespace: it.Workload.Namespace, Name: it.Workload.Name}}
	q := map[string]string{sg.Resource: kubeQuantity(sg.Resource, sg.To)}
	if sg.Code == model.SuggestRaiseLimit {
		c.Limits = q
	} else {
		c.Requests = q
	}
	return c
}

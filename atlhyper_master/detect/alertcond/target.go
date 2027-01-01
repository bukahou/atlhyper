package alertcond

import (
	"context"
	"errors"
	"fmt"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// ErrorGroupBriefReader 一种错误的名目（errorgroups.Service 满足）
type ErrorGroupBriefReader interface {
	GroupBrief(ctx context.Context, clusterID, fingerprint string) (*model.ErrorGroupBrief, bool, error)
}

// SetErrorBriefs 接上错误种类：条件盯的是一种错误时写出是哪一种（服务、类型、操作）
func (s *Service) SetErrorBriefs(r ErrorGroupBriefReader) { s.briefs = r }

// DescribeTarget 一条条件盯的对象（内容完整；给谁看由 ConditionTargetView.ForReader 裁）。条件已删除返回 model.ErrConditionNotFound
func (s *Service) DescribeTarget(ctx context.Context, conditionID string) (*model.ConditionTargetView, error) {
	r, err := s.repo.Get(ctx, conditionID)
	if err != nil {
		return nil, fmt.Errorf("读告警条件: %w", err)
	}
	if r == nil {
		return nil, model.ErrConditionNotFound
	}
	c, err := toModel(r)
	if err != nil {
		return nil, err
	}
	if c.Target.Kind != model.ConditionTargetErrorGroup {
		return &model.ConditionTargetView{Kind: c.Target.Kind, Namespace: c.Target.Namespace, Name: c.Target.Name}, nil
	}
	var brief *model.ErrorGroupBrief
	if s.briefs != nil {
		b, found, err := s.briefs.GroupBrief(ctx, c.ClusterID, c.Target.Name)
		if err != nil {
			return nil, err
		}
		if found {
			brief = b
		}
	}
	return model.ConditionTargetOfError(c.Target.Name, brief), nil
}

// DescribeIncidentTarget 一起事件由条件开立时它盯的对象：不是条件开的为 nil；条件已删除为 Deleted；读不到为 Unavailable（⛔ 不当成没有）
func DescribeIncidentTarget(ctx context.Context, d interface {
	DescribeTarget(ctx context.Context, conditionID string) (*model.ConditionTargetView, error)
}, source, conditionID string) *model.ConditionTargetView {
	if d == nil || source != database.IncidentSourceCondition || conditionID == "" {
		return nil
	}
	v, err := d.DescribeTarget(ctx, conditionID)
	switch {
	case errors.Is(err, model.ErrConditionNotFound):
		return &model.ConditionTargetView{Deleted: true}
	case err != nil:
		log.Warn("读告警条件盯的对象失败", "condition", conditionID, "err", err)
		return &model.ConditionTargetView{Unavailable: true}
	}
	return v
}

// WatchingIncidents 盯着某种错误的条件开的、还没关闭的事件：指纹 → 事件编号（错误分组反查「哪起事件在盯它」）
func (s *Service) WatchingIncidents(ctx context.Context, clusterID string) (map[string]string, error) {
	rows, err := s.repo.List(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读告警条件: %w", err)
	}
	byCondition := map[string]string{}
	for _, r := range rows {
		c, err := toModel(r)
		if err != nil {
			return nil, err
		}
		if c.Target.Kind == model.ConditionTargetErrorGroup {
			byCondition[c.ID] = c.Target.Name
		}
	}
	out := map[string]string{}
	if len(byCondition) == 0 {
		return out, nil
	}
	incidents, _, err := s.sink.GetIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: clusterID, Limit: maxWatchedIncidents})
	if err != nil {
		return nil, fmt.Errorf("读事件: %w", err)
	}
	for _, inc := range incidents {
		fp, ok := byCondition[inc.ConditionID]
		if !ok || inc.Source != database.IncidentSourceCondition || inc.State == aiops.StateStable {
			continue
		}
		if _, seen := out[fp]; !seen { // 新的在前：取最近开的那一起
			out[fp] = inc.ID
		}
	}
	return out, nil
}

// maxWatchedIncidents 反查时最多看最近多少起事件
const maxWatchedIncidents = 200

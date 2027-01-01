package service

import (
	"context"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// QueryIncidentList 事件列表除各起事件之外另要的几样
type QueryIncidentList interface {
	// GetAIOpsPlannedRepeats 最近 30 天计划内的中断，同一个来源的收成一行，最近断过的在前；没有时为空数组
	GetAIOpsPlannedRepeats(ctx context.Context, clusterID string) ([]aiops.PlannedRepeat, error)
	// GetIncidentCauses 这几起各查到哪一步、为什么（列表用，一次读完）；每一起都有一份
	GetIncidentCauses(ctx context.Context, clusterID string, incidentIDs []string) (map[string]*model.IncidentCause, error)
}

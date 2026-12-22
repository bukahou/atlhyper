package query

import (
	"context"
	"fmt"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/maintenance"
)

// GetAIOpsLatestExpectedRound 见 service.QueryAIOps：先取最近一起计划内的，再把同一次的都找出来
func (q *AIOpsQuery) GetAIOpsLatestExpectedRound(ctx context.Context, clusterID string, grouped bool) (*aiops.ExpectedRound, error) {
	if q.aiopsEngine == nil {
		return nil, nil
	}
	latest, _, err := q.aiopsEngine.GetIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: clusterID, Grouped: grouped, Expected: aiops.ExpectedOnly, Limit: 1})
	if err != nil {
		return nil, fmt.Errorf("读最近一起计划内的中断: %w", err)
	}
	if len(latest) == 0 {
		return nil, nil
	}
	// 同一次里的各起，开始时刻相差不会超过一次时段的最长时长；转成了正常故障的也要数，所以不按计划内筛
	nearby, err := q.allIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: clusterID, Grouped: grouped, From: latest[0].StartedAt.Add(-maintenance.MaxDuration)})
	if err != nil {
		return nil, fmt.Errorf("读同一次计划内的中断: %w", err)
	}
	return aiops.LatestExpectedRound(latest[0], nearby), nil
}

package incidents

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// GetAIOpsPlannedRepeats 见 service.QueryAIOps
func (q *AIOpsQuery) GetAIOpsPlannedRepeats(ctx context.Context, clusterID string) ([]aiops.PlannedRepeat, error) {
	if q.aiopsEngine == nil {
		return []aiops.PlannedRepeat{}, nil
	}
	planned, err := q.allIncidents(ctx, aiops.IncidentQueryOpts{ClusterID: clusterID, Expected: aiops.ExpectedOnly, From: time.Now().AddDate(0, 0, -model.IncidentRepeatedDays)})
	if err != nil {
		return nil, fmt.Errorf("读计划内的中断: %w", err)
	}
	return aiops.PlannedRepeatsOf(planned), nil
}

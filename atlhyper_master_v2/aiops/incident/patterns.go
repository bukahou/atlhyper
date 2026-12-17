// atlhyper_master_v2/aiops/incident/patterns.go
// 历史事件模式查询
package incident

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/aiops"
)

// GetPatterns 获取与指定实体相关的历史事件模式
func (s *Store) GetPatterns(ctx context.Context, clusterID, entityKey string, since time.Time) ([]*aiops.IncidentPattern, error) {
	incidents, err := s.repo.ListByEntity(ctx, clusterID, aiops.ServiceKeyAliases(entityKey), since)
	if err != nil {
		return nil, fmt.Errorf("查实体 %s 的事件历史: %w", entityKey, err)
	}

	if len(incidents) == 0 {
		return nil, nil
	}

	// 统计模式
	var totalDuration int64
	var lastOccurrence time.Time
	aiopsIncidents := make([]*aiops.Incident, len(incidents))

	for i, inc := range incidents {
		v := toAIOpsIncident(inc)
		aiopsIncidents[i] = &v
		totalDuration += inc.DurationS
		if inc.StartedAt.After(lastOccurrence) {
			lastOccurrence = inc.StartedAt
		}
	}

	avgDuration := 0.0
	if len(incidents) > 0 {
		avgDuration = float64(totalDuration) / float64(len(incidents))
	}

	return []*aiops.IncidentPattern{
		{
			EntityKey:      entityKey,
			PatternCount:   len(incidents),
			AvgDuration:    avgDuration,
			LastOccurrence: lastOccurrence,
			Incidents:      aiopsIncidents,
		},
	}, nil
}

// aiops_incident_list.go 事件列表：筛选条件拼成查询，列出与计数，按实体列出。

package portable

import (
	"strings"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// IsExpected 现在按计划内算的：标了计划内、还没转成正常故障
const IsExpected = `(expected_kind != '' AND expected_overdue_at IS NULL)`

// notExpected 接在统计的条件后面：计划内的中断不算进去，转成正常故障后才算
const notExpected = ` AND NOT ` + IsExpected

func (d *AIOpsIncidentDialect) SelectIncidentsByEntity(clusterID string, entityKeys []string, since time.Time) (string, []any) {
	sinceStr := database.Stamp(since)
	in := strings.TrimSuffix(strings.Repeat("?,", len(entityKeys)), ",")
	args := []any{clusterID, sinceStr}
	for _, k := range entityKeys {
		args = append(args, k)
	}
	for _, k := range entityKeys {
		args = append(args, k)
	}
	return `SELECT ` + d.IncidentColumns("i.") + `
		FROM aiops_incidents i
		WHERE i.cluster_id = ? AND i.started_at >= ?
			AND (i.subject IN (` + in + `) OR EXISTS (
				SELECT 1 FROM aiops_incident_entities e WHERE e.incident_id = i.id AND e.entity_key IN (` + in + `)))
		ORDER BY i.started_at DESC`, args
}

func (d *AIOpsIncidentDialect) SelectHavingTimeline(eventType string, incidentIDs ...string) (string, []any) {
	args := []any{eventType}
	for _, id := range incidentIDs {
		args = append(args, id)
	}
	return "SELECT DISTINCT incident_id FROM aiops_incident_timeline WHERE event_type = ? AND incident_id IN (" + SpacedPlaceholders(len(incidentIDs)) + ")", args
}

// SpacedPlaceholders n 个 ?，逗号加空格分隔；n 为 0 时给 NULL（IN (NULL) 什么都不匹配）
func SpacedPlaceholders(n int) string {
	if n == 0 {
		return "NULL"
	}
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

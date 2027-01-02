package mysql

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type aiToolStatsDialect struct{}

func (d *Dialect) AIToolStats() database.AIToolStatsDialect { return &aiToolStatsDialect{} }

// CountToolCalls 按工具、结果、耗时合起来（中间值与 P95 由上层按次数加权算）。调用说明超长被截断时不是完整的 JSON：
// 集群与结果大小当作没记下，次数照数；没带集群的（与集群无关的工具、入口就拒绝的）也照数
func (d *aiToolStatsDialect) CountToolCalls(q database.AuditToolCallQuery) (string, []any) {
	const chars = "CASE WHEN JSON_VALID(request_body) THEN CAST(JSON_UNQUOTE(JSON_EXTRACT(request_body, '$.resultChars')) AS SIGNED) END"
	const cluster = "CASE WHEN JSON_VALID(request_body) THEN JSON_UNQUOTE(JSON_EXTRACT(request_body, '$.cluster')) END"
	query := "SELECT path, COALESCE(error_message, '') AS code, duration_ms, COUNT(*), COALESCE(SUM(" + chars + "), 0), COUNT(" + chars + ")" +
		" FROM audit_logs WHERE resource = ? AND source = ? AND timestamp >= ? AND timestamp < ?"
	args := []any{q.Resource, q.Source, portable.UTCStamp(q.Since), portable.UTCStamp(q.Until)}
	if q.ClusterID != "" {
		query += " AND COALESCE(" + cluster + ", '') IN ('', ?)"
		args = append(args, q.ClusterID)
	}
	return query + " GROUP BY path, code, duration_ms ORDER BY path, code, duration_ms", args
}

func (d *aiToolStatsDialect) SumReusedConclusions(clusterID, eventType, skipReason string, since, until time.Time) (string, []any) {
	return `SELECT COUNT(*), COALESCE(SUM(CAST(JSON_UNQUOTE(JSON_EXTRACT(t.detail, '$.lastTokens')) AS SIGNED)), 0)
		FROM aiops_incident_timeline t JOIN aiops_incidents i ON i.id = t.incident_id
		WHERE t.event_type = ? AND t.timestamp >= ? AND t.timestamp < ? AND i.cluster_id = ?
		  AND CASE WHEN JSON_VALID(t.detail) THEN JSON_UNQUOTE(JSON_EXTRACT(t.detail, '$.reason')) END = ?`,
		[]any{eventType, portable.UTCStamp(since), portable.UTCStamp(until), clusterID, skipReason}
}

// MySQL EventDialect 实现
package mysql

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type eventDialect struct{ portable.EventDialect }

// Upsert 按去重键写入事件。
//
// 调用方传入的 count 是 K8s 报告的「当前累计次数」，不是增量：同一条事件会随每份快照
// 重复到达，所以冲突时取较大值而不是相加。时间与消息只在新记录不比已存记录旧时更新，
// 避免 K8s 事件过期后重新计数、或记录乱序到达时回退。
func (d *eventDialect) Upsert(event *database.ClusterEvent) (string, []any) {
	now := portable.UTCStamp(time.Now())
	query := `
		INSERT INTO cluster_events (
			dedup_key, cluster_id, namespace, name, type, reason, message,
			source_component, source_host,
			involved_kind, involved_name, involved_namespace,
			first_timestamp, last_timestamp, count, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			count = GREATEST(cluster_events.count, VALUES(count)),
			message = CASE WHEN VALUES(last_timestamp) >= cluster_events.last_timestamp
				THEN VALUES(message) ELSE cluster_events.message END,
			last_timestamp = GREATEST(cluster_events.last_timestamp, VALUES(last_timestamp)),
			source_host = CASE WHEN cluster_events.source_host = ''
				THEN VALUES(source_host) ELSE cluster_events.source_host END,
			updated_at = VALUES(updated_at)
	`
	args := []any{
		event.DedupKey, event.ClusterID, event.Namespace, event.Name,
		event.Type, event.Reason, event.Message,
		event.SourceComponent, event.SourceHost,
		event.InvolvedKind, event.InvolvedName, event.InvolvedNamespace,
		portable.UTCStamp(event.FirstTimestamp),
		portable.UTCStamp(event.LastTimestamp),
		event.Count, now, now,
	}
	return query, args
}

func (d *eventDialect) DeleteOldest(clusterID string, count int64) (string, []any) {
	return `
		DELETE FROM cluster_events WHERE cluster_id = ?
		ORDER BY last_timestamp ASC LIMIT ?
	`, []any{clusterID, count}
}

func (d *eventDialect) CountByHourAndKind(clusterID string, since time.Time) (string, []any) {
	query := `
		SELECT
			LEFT(last_timestamp, 13) as hour,
			involved_kind,
			COUNT(*) as count
		FROM cluster_events
		WHERE cluster_id = ? AND last_timestamp >= ?
		GROUP BY hour, involved_kind
		ORDER BY hour ASC, count DESC
	`
	return query, []any{clusterID, portable.UTCStamp(since)}
}

var _ database.EventDialect = (*eventDialect)(nil)

// AIOps 事件 MySQL 方言实现
package mysql

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type aIOpsIncidentDialect struct{ portable.AIOpsIncidentDialect }

func (d *aIOpsIncidentDialect) RaiseSeverity(id, newSeverity string, peakRisk float64) (string, []any) {
	return `UPDATE aiops_incidents SET
			severity = CASE WHEN ` + portable.SeverityRank("?") + ` > ` + portable.SeverityRank("severity") + ` THEN ? ELSE severity END,
			peak_risk = GREATEST(peak_risk, ?)
		WHERE id = ?`, []any{newSeverity, newSeverity, peakRisk, id}
}

// SetAnomalyDuration 时长按整秒相减：时刻是 UTC 的文字，先读成时刻再减
func (d *aIOpsIncidentDialect) SetAnomalyDuration(id string, endedAt time.Time) (string, []any) {
	return `UPDATE aiops_incidents SET
			duration_s = TIMESTAMPDIFF(SECOND, STR_TO_DATE(started_at, '%Y-%m-%dT%H:%i:%sZ'), STR_TO_DATE(?, '%Y-%m-%dT%H:%i:%sZ'))
		WHERE id = ?`,
		[]any{portable.UTCStamp(endedAt), id}
}

// Resolve 时长是「异常持续了多久」，不含恢复观察期：
// 从观察期关闭的事件沿用进入观察期时记下的值（MySQL 从左往右改，state 要放在 duration_s 后面：CASE 里才读得到更新前的）；
// 其余（失联关闭时还在警告 / 事件中）算到关闭时刻。
func (d *aIOpsIncidentDialect) Resolve(id string, resolvedAt time.Time, reason string) (string, []any) {
	return `UPDATE aiops_incidents SET
			duration_s = CASE WHEN state = 'recovery' AND duration_s > 0 THEN duration_s
				ELSE TIMESTAMPDIFF(SECOND, STR_TO_DATE(started_at, '%Y-%m-%dT%H:%i:%sZ'), STR_TO_DATE(?, '%Y-%m-%dT%H:%i:%sZ')) END,
			state = 'stable', resolved_at = ?, close_reason = ?
		WHERE id = ?`,
		[]any{portable.UTCStamp(resolvedAt), portable.UTCStamp(resolvedAt), reason, id}
}

func (d *aIOpsIncidentDialect) UpdatePeakRisk(id string, peakRisk float64) (string, []any) {
	return `UPDATE aiops_incidents SET peak_risk = GREATEST(peak_risk, ?) WHERE id = ?`, []any{peakRisk, id}
}

func (d *aIOpsIncidentDialect) InsertEntity(entity *database.AIOpsIncidentEntity) (string, []any) {
	return `REPLACE INTO aiops_incident_entities (incident_id, entity_key, entity_type, r_local, r_final, role)
		VALUES (?, ?, ?, ?, ?, ?)`,
		[]any{entity.IncidentID, entity.EntityKey, entity.EntityType, entity.RLocal, entity.RFinal, entity.Role}
}

func (d *aIOpsIncidentDialect) UpsertSignal(signal *database.AIOpsIncidentSignal) (string, []any) {
	return `INSERT INTO aiops_incident_signals
			(incident_id, entity_key, metric, first_seen, last_seen, hits, max_score, detail, reason, model_detail, usual, memory)
		VALUES (?, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			last_seen = VALUES(last_seen),
			hits = aiops_incident_signals.hits + 1,
			max_score = GREATEST(aiops_incident_signals.max_score, VALUES(max_score)),
			detail = VALUES(detail),
			reason = VALUES(reason),
			model_detail = VALUES(model_detail), usual = VALUES(usual), memory = VALUES(memory)`,
		[]any{signal.IncidentID, signal.EntityKey, signal.Metric,
			portable.UTCStamp(signal.LastSeen), portable.UTCStamp(signal.LastSeen),
			signal.MaxScore, signal.Detail, signal.Reason, signal.ModelDetail, signal.UsualJSON, signal.MemoryJSON}
}

func (d *aIOpsIncidentDialect) SaveLink(link *database.AIOpsIncidentLink) (string, []any) {
	return `INSERT INTO aiops_incident_links (incident_id, cluster_id, root_incident_id, path, linked_at, unlinked_at)
		VALUES (?, ?, ?, ?, ?, NULL)
		ON DUPLICATE KEY UPDATE
			cluster_id = VALUES(cluster_id),
			root_incident_id = VALUES(root_incident_id),
			path = VALUES(path),
			linked_at = VALUES(linked_at),
			unlinked_at = NULL`,
		[]any{link.IncidentID, link.ClusterID, link.RootIncidentID, link.Path, portable.UTCStamp(link.LinkedAt)}
}

// resolvedBeforeIDs 要删的事件，先取成临时的一张：里面看了方案，删方案的那一句不能直接读正在删的表
const resolvedBeforeIDs = "SELECT id FROM (SELECT DISTINCT id FROM aiops_incidents WHERE " + portable.ResolvedBefore + ") r"

func (d *aIOpsIncidentDialect) DeleteResolvedChildren() []string {
	return []string{
		"DELETE FROM action_plan_steps WHERE plan_id IN (SELECT id FROM action_plans WHERE incident_id != '' AND incident_id IN (" + resolvedBeforeIDs + "))",
		"DELETE FROM action_plans WHERE incident_id != '' AND incident_id IN (" + resolvedBeforeIDs + ")",
		"DELETE FROM incident_owners WHERE incident_id IN (" + resolvedBeforeIDs + ")",
		"DELETE FROM incident_owner_versions WHERE incident_id IN (" + resolvedBeforeIDs + ")",
		"DELETE FROM incident_postmortems WHERE incident_id IN (" + resolvedBeforeIDs + ")",
	}
}

// UpsertImpact 首次与经哪条路取第一次的；最近时刻、失败次数、峰值错误率取大（时刻是同一格式的 UTC 文本，按字符串比即按时间比）。
// 这起事件已有 limit 个对象、且这个对象还没有时不插入（影响 0 行）；已有的照常更新
func (d *aIOpsIncidentDialect) UpsertImpact(impact *database.AIOpsIncidentImpact, limit int) (string, []any) {
	var peak any
	if impact.PeakErrorPct != nil {
		peak = *impact.PeakErrorPct
	}
	return `INSERT INTO aiops_incident_impacts (` + portable.ImpactCols + `) SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ? FROM DUAL
		WHERE (SELECT COUNT(*) FROM aiops_incident_impacts WHERE incident_id = ?) < ?
			OR EXISTS (SELECT 1 FROM aiops_incident_impacts WHERE incident_id = ? AND entity_key = ?)
		ON DUPLICATE KEY UPDATE
			last_seen = GREATEST(last_seen, VALUES(last_seen)),
			failed_calls = GREATEST(failed_calls, VALUES(failed_calls)),
			peak_error_pct = CASE
				WHEN VALUES(peak_error_pct) IS NULL THEN peak_error_pct
				WHEN peak_error_pct IS NULL THEN VALUES(peak_error_pct)
				ELSE GREATEST(peak_error_pct, VALUES(peak_error_pct)) END`,
		[]any{impact.IncidentID, impact.ClusterID, impact.EntityKey, impact.Kind, impact.Via, impact.Edge, impact.Source,
			portable.UTCStamp(impact.FirstSeen), portable.UTCStamp(impact.LastSeen), impact.FailedCalls, peak,
			impact.IncidentID, limit, impact.IncidentID, impact.EntityKey}
}

func (d *aIOpsIncidentDialect) MarkImpactChecked(incidentID, source string, at time.Time) (string, []any) {
	return `INSERT INTO aiops_incident_impact_checks (incident_id, source, checked_at) VALUES (?, ?, ?) ON DUPLICATE KEY UPDATE source = source`,
		[]any{incidentID, source, portable.UTCStamp(at)}
}

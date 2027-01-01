// AIOps 事件 SQLite 方言实现
package sqlite

import (
	"time"

	"AtlHyper/atlhyper_master/shared/severity"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type aIOpsIncidentDialect struct{ portable.AIOpsIncidentDialect }

func (d *aIOpsIncidentDialect) RaiseSeverity(id, newSeverity string, peakRisk float64) (string, []any) {
	return `UPDATE aiops_incidents SET
			severity = CASE WHEN ` + severity.RankSQL("?") + ` > ` + severity.RankSQL("severity") + ` THEN ? ELSE severity END,
			peak_risk = MAX(peak_risk, ?)
		WHERE id = ?`, []any{newSeverity, newSeverity, peakRisk, id}
}

// SetAnomalyDuration 时长按整秒相减：julianday 相减再乘 86400 是浮点运算，截断后会少 1 秒
func (d *aIOpsIncidentDialect) SetAnomalyDuration(id string, endedAt time.Time) (string, []any) {
	return `UPDATE aiops_incidents SET
			duration_s = CAST(strftime('%s', ?) AS INTEGER) - CAST(strftime('%s', started_at) AS INTEGER)
		WHERE id = ?`,
		[]any{portable.UTCStamp(endedAt), id}
}

// Resolve 时长是「异常持续了多久」，不含恢复观察期：
// 从观察期关闭的事件沿用进入观察期时记下的值（CASE 里读到的是更新前的 state）；
// 其余（失联关闭时还在警告 / 事件中）算到关闭时刻。
func (d *aIOpsIncidentDialect) Resolve(id string, resolvedAt time.Time, reason string) (string, []any) {
	return `UPDATE aiops_incidents SET
			duration_s = CASE WHEN state = 'recovery' AND duration_s > 0 THEN duration_s
				ELSE CAST(strftime('%s', ?) AS INTEGER) - CAST(strftime('%s', started_at) AS INTEGER) END,
			state = 'stable', resolved_at = ?, close_reason = ?
		WHERE id = ?`,
		[]any{portable.UTCStamp(resolvedAt), portable.UTCStamp(resolvedAt), reason, id}
}

func (d *aIOpsIncidentDialect) UpdatePeakRisk(id string, peakRisk float64) (string, []any) {
	return `UPDATE aiops_incidents SET peak_risk = MAX(peak_risk, ?) WHERE id = ?`, []any{peakRisk, id}
}

func (d *aIOpsIncidentDialect) InsertEntity(entity *database.AIOpsIncidentEntity) (string, []any) {
	return `INSERT OR REPLACE INTO aiops_incident_entities (incident_id, entity_key, entity_type, r_local, r_final, role)
		VALUES (?, ?, ?, ?, ?, ?)`,
		[]any{entity.IncidentID, entity.EntityKey, entity.EntityType, entity.RLocal, entity.RFinal, entity.Role}
}

func (d *aIOpsIncidentDialect) UpsertSignal(signal *database.AIOpsIncidentSignal) (string, []any) {
	return `INSERT INTO aiops_incident_signals
			(incident_id, entity_key, metric, first_seen, last_seen, hits, max_score, detail, reason, model_detail, usual, memory)
		VALUES (?, ?, ?, ?, ?, 1, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(incident_id, entity_key, metric) DO UPDATE SET
			last_seen = excluded.last_seen,
			hits = aiops_incident_signals.hits + 1,
			max_score = MAX(aiops_incident_signals.max_score, excluded.max_score),
			detail = excluded.detail,
			reason = excluded.reason,
			model_detail = excluded.model_detail, usual = excluded.usual, memory = excluded.memory`,
		[]any{signal.IncidentID, signal.EntityKey, signal.Metric,
			portable.UTCStamp(signal.LastSeen), portable.UTCStamp(signal.LastSeen),
			signal.MaxScore, signal.Detail, signal.Reason, signal.ModelDetail, signal.UsualJSON, signal.MemoryJSON}
}

func (d *aIOpsIncidentDialect) SaveLink(link *database.AIOpsIncidentLink) (string, []any) {
	return `INSERT INTO aiops_incident_links (incident_id, cluster_id, root_incident_id, path, linked_at, unlinked_at)
		VALUES (?, ?, ?, ?, ?, NULL)
		ON CONFLICT(incident_id) DO UPDATE SET
			cluster_id = excluded.cluster_id,
			root_incident_id = excluded.root_incident_id,
			path = excluded.path,
			linked_at = excluded.linked_at,
			unlinked_at = NULL`,
		[]any{link.IncidentID, link.ClusterID, link.RootIncidentID, link.Path, portable.UTCStamp(link.LinkedAt)}
}

const resolvedBeforeIDs = "SELECT id FROM aiops_incidents WHERE " + portable.ResolvedBefore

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
	return `INSERT INTO aiops_incident_impacts (` + portable.ImpactCols + `) SELECT ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?
		WHERE (SELECT COUNT(*) FROM aiops_incident_impacts WHERE incident_id = ?) < ?
			OR EXISTS (SELECT 1 FROM aiops_incident_impacts WHERE incident_id = ? AND entity_key = ?)
		ON CONFLICT(incident_id, entity_key) DO UPDATE SET
			last_seen = MAX(last_seen, excluded.last_seen),
			failed_calls = MAX(failed_calls, excluded.failed_calls),
			peak_error_pct = CASE
				WHEN excluded.peak_error_pct IS NULL THEN peak_error_pct
				WHEN peak_error_pct IS NULL THEN excluded.peak_error_pct
				ELSE MAX(peak_error_pct, excluded.peak_error_pct) END`,
		[]any{impact.IncidentID, impact.ClusterID, impact.EntityKey, impact.Kind, impact.Via, impact.Edge, impact.Source,
			portable.UTCStamp(impact.FirstSeen), portable.UTCStamp(impact.LastSeen), impact.FailedCalls, peak,
			impact.IncidentID, limit, impact.IncidentID, impact.EntityKey}
}

func (d *aIOpsIncidentDialect) MarkImpactChecked(incidentID, source string, at time.Time) (string, []any) {
	return `INSERT OR IGNORE INTO aiops_incident_impact_checks (incident_id, source, checked_at) VALUES (?, ?, ?)`,
		[]any{incidentID, source, portable.UTCStamp(at)}
}

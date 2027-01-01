// AIOps 事件里写法通用的语句
package portable

import (
	"database/sql"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// AIOpsIncidentDialect AIOps 事件
type AIOpsIncidentDialect struct{}

// incidentColumns 事件表的列，顺序与 ScanIncident 一致
var incidentColumns = []string{
	"id", "cluster_id", "state", "severity", "subject", "root_cause", "peak_risk",
	"started_at", "escalated_at", "resolved_at", "close_reason", "duration_s", "recurrence", "summary", "created_at",
	"source", "condition_id", "detector_key", "detector_target", "previous_incident_id", "cogroup_id", "cogroup_rule",
	"expected_kind", "expected_ref", "expected_label", "expected_until", "expected_overdue_at", "happened", "times_real", "blamed",
}

func (d *AIOpsIncidentDialect) IncidentColumns(prefix string) string {
	return prefix + strings.Join(incidentColumns, ", "+prefix)
}

func (d *AIOpsIncidentDialect) InsertIncident(inc *database.AIOpsIncident) (string, []any) {
	source := inc.Source
	if source == "" {
		source = database.IncidentSourceDetected
	}
	return `INSERT INTO aiops_incidents (id, cluster_id, state, severity, subject, root_cause, peak_risk, started_at, summary, created_at, source, condition_id, detector_key, detector_target, previous_incident_id,
			expected_kind, expected_ref, expected_label, expected_until, times_real)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		[]any{inc.ID, inc.ClusterID, inc.State, inc.Severity, inc.Subject, inc.RootCause, inc.PeakRisk,
			UTCStamp(inc.StartedAt), inc.Summary, UTCStamp(inc.CreatedAt), source, inc.ConditionID, inc.DetectorKey, inc.DetectorTarget, inc.PreviousIncidentID,
			inc.ExpectedKind, inc.ExpectedRef, inc.ExpectedLabel, NullableStamp(inc.ExpectedUntil), inc.TimesReal}
}

// SetExpected 已转成正常故障的不动
func (d *AIOpsIncidentDialect) SetExpected(id, ref, label string, until time.Time) (string, []any) {
	return `UPDATE aiops_incidents SET expected_ref = ?, expected_label = ?, expected_until = ?
		WHERE id = ? AND expected_kind != '' AND expected_overdue_at IS NULL`, []any{ref, label, UTCStamp(until), id}
}

// MarkExpectedOverdue 转过的不改时刻
func (d *AIOpsIncidentDialect) MarkExpectedOverdue(id string, at time.Time) (string, []any) {
	return `UPDATE aiops_incidents SET expected_overdue_at = ? WHERE id = ? AND expected_kind != '' AND expected_overdue_at IS NULL`,
		[]any{UTCStamp(at), id}
}

// SelectFollowing 接在这一起后面另开的那一起（按前一起反查；不止一起时取最早开始的）
func (d *AIOpsIncidentDialect) SelectFollowing(id string) (string, []any) {
	return `SELECT ` + d.IncidentColumns("") + ` FROM aiops_incidents WHERE previous_incident_id = ? AND previous_incident_id != '' ORDER BY started_at LIMIT 1`, []any{id}
}

// SetCoGroup 把几起事件记进同一组（同一时刻一起出问题的）
func (d *AIOpsIncidentDialect) SetCoGroup(groupID string, incidentIDs []string) (string, []any) {
	args := []any{groupID}
	for _, id := range incidentIDs {
		args = append(args, id)
	}
	return `UPDATE aiops_incidents SET cogroup_id = ? WHERE id IN (?` + strings.Repeat(", ?", len(incidentIDs)-1) + `)`, args
}

// SetBlamed 记下一起事件多出来的时间或失败花在哪一处
func (d *AIOpsIncidentDialect) SetBlamed(incidentID, blamed string) (string, []any) {
	return `UPDATE aiops_incidents SET blamed = ? WHERE id = ?`, []any{blamed, incidentID}
}

// SetCoGroupRule 记下一起事件按副本归组的规则
func (d *AIOpsIncidentDialect) SetCoGroupRule(incidentID, rule string) (string, []any) {
	return `UPDATE aiops_incidents SET cogroup_rule = ? WHERE id = ?`, []any{rule, incidentID}
}

// SelectCoGroup 一组里的各起，按开立先后
func (d *AIOpsIncidentDialect) SelectCoGroup(groupID string) (string, []any) {
	return `SELECT ` + d.IncidentColumns("") + ` FROM aiops_incidents WHERE cogroup_id = ? AND cogroup_id != '' ORDER BY created_at, subject, id`, []any{groupID}
}

// SelectForCoGroups 启动时放回归组判断要的事件：since 之后开立的（窗口判断），以及没关闭、在组里的
func (d *AIOpsIncidentDialect) SelectForCoGroups(since time.Time) (string, []any) {
	return `SELECT ` + d.IncidentColumns("") + ` FROM aiops_incidents WHERE created_at >= ? OR (cogroup_id != '' AND resolved_at IS NULL) ORDER BY created_at`,
		[]any{database.Stamp(since)}
}

func (d *AIOpsIncidentDialect) SelectByID(id string) (string, []any) {
	return `SELECT ` + d.IncidentColumns("") + ` FROM aiops_incidents WHERE id = ?`, []any{id}
}

func (d *AIOpsIncidentDialect) UpdateState(id, state string) (string, []any) {
	return `UPDATE aiops_incidents SET state = ? WHERE id = ?`, []any{state, id}
}

func (d *AIOpsIncidentDialect) MarkEscalated(id string, escalatedAt time.Time) (string, []any) {
	return `UPDATE aiops_incidents SET escalated_at = ? WHERE id = ? AND escalated_at IS NULL`,
		[]any{UTCStamp(escalatedAt), id}
}

func (d *AIOpsIncidentDialect) UpdateRootCause(id, rootCause string) (string, []any) {
	return `UPDATE aiops_incidents SET root_cause = ? WHERE id = ?`, []any{rootCause, id}
}

// Recur 已关闭（stable，有结束时间）的不动：迟到的复发不把关闭了的事件重开
func (d *AIOpsIncidentDialect) Recur(id, state, eventType string, at time.Time) (string, []any) {
	return `UPDATE aiops_incidents SET recurrence = recurrence + 1, state = ?
		WHERE id = ? AND state <> 'stable' AND resolved_at IS NULL
		AND NOT EXISTS (SELECT 1 FROM aiops_incident_timeline WHERE incident_id = ? AND event_type = ? AND timestamp = ?)`,
		[]any{state, id, id, eventType, UTCStamp(at)}
}

func (d *AIOpsIncidentDialect) CountTimelineAt(incidentID, eventType string, at time.Time) (string, []any) {
	return `SELECT COUNT(*) FROM aiops_incident_timeline WHERE incident_id = ? AND event_type = ? AND timestamp = ?`,
		[]any{incidentID, eventType, UTCStamp(at)}
}

func (d *AIOpsIncidentDialect) SelectEntities(incidentID string) (string, []any) {
	return `SELECT incident_id, entity_key, entity_type, r_local, r_final, role
		FROM aiops_incident_entities WHERE incident_id = ?`, []any{incidentID}
}

func (d *AIOpsIncidentDialect) InsertTimeline(entry *database.AIOpsIncidentTimeline) (string, []any) {
	return `INSERT INTO aiops_incident_timeline (incident_id, timestamp, event_type, entity_key, detail, model_detail)
		VALUES (?, ?, ?, ?, ?, ?)`,
		[]any{entry.IncidentID, UTCStamp(entry.Timestamp), entry.EventType, entry.EntityKey, entry.Detail, entry.ModelDetail}
}

func (d *AIOpsIncidentDialect) SelectTimeline(incidentID string) (string, []any) {
	return `SELECT id, incident_id, timestamp, event_type, entity_key, detail, model_detail
		FROM aiops_incident_timeline WHERE incident_id = ? ORDER BY timestamp ASC`, []any{incidentID}
}

func (d *AIOpsIncidentDialect) ScanSignal(rows *sql.Rows) (*database.AIOpsIncidentSignal, error) {
	s := &database.AIOpsIncidentSignal{}
	var firstSeen, lastSeen string
	if err := rows.Scan(&s.IncidentID, &s.EntityKey, &s.Metric, &firstSeen, &lastSeen, &s.Hits, &s.MaxScore, &s.Detail, &s.Reason, &s.ModelDetail, &s.UsualJSON, &s.MemoryJSON); err != nil {
		return nil, err
	}
	s.FirstSeen, _ = time.Parse(time.RFC3339, firstSeen)
	s.LastSeen, _ = time.Parse(time.RFC3339, lastSeen)
	return s, nil
}

func (d *AIOpsIncidentDialect) UnlinkIncident(incidentID string, at time.Time) (string, []any) {
	return `UPDATE aiops_incident_links SET unlinked_at = ? WHERE incident_id = ? AND unlinked_at IS NULL`,
		[]any{UTCStamp(at), incidentID}
}

func (d *AIOpsIncidentDialect) SelectActiveLinks(clusterID string) (string, []any) {
	query := `SELECT incident_id, cluster_id, root_incident_id, path, linked_at, unlinked_at
		FROM aiops_incident_links WHERE unlinked_at IS NULL`
	if clusterID == "" {
		return query + ` ORDER BY linked_at`, nil
	}
	return query + ` AND cluster_id = ? ORDER BY linked_at`, []any{clusterID}
}

func (d *AIOpsIncidentDialect) SelectEverLinks(clusterID string) (string, []any) {
	query := `SELECT incident_id, cluster_id, root_incident_id, path, linked_at, unlinked_at FROM aiops_incident_links`
	if clusterID == "" {
		return query + ` ORDER BY linked_at`, nil
	}
	return query + ` WHERE cluster_id = ? ORDER BY linked_at`, []any{clusterID}
}

func (d *AIOpsIncidentDialect) ScanLink(rows *sql.Rows) (*database.AIOpsIncidentLink, error) {
	link := &database.AIOpsIncidentLink{}
	var linkedAt string
	var unlinkedAt sql.NullString
	if err := rows.Scan(&link.IncidentID, &link.ClusterID, &link.RootIncidentID, &link.Path, &linkedAt, &unlinkedAt); err != nil {
		return nil, err
	}
	link.LinkedAt, _ = time.Parse(time.RFC3339, linkedAt)
	if unlinkedAt.Valid {
		t, _ := time.Parse(time.RFC3339, unlinkedAt.String)
		link.UnlinkedAt = &t
	}
	return link, nil
}

func (d *AIOpsIncidentDialect) ScanIncident(rows *sql.Rows) (*database.AIOpsIncident, error) {
	inc := &database.AIOpsIncident{}
	var startedAt, createdAt string
	var escalatedAt, resolvedAt, rootCause, summary, expectedUntil, expectedOverdueAt sql.NullString
	err := rows.Scan(&inc.ID, &inc.ClusterID, &inc.State, &inc.Severity, &inc.Subject, &rootCause, &inc.PeakRisk,
		&startedAt, &escalatedAt, &resolvedAt, &inc.CloseReason, &inc.DurationS, &inc.Recurrence, &summary, &createdAt,
		&inc.Source, &inc.ConditionID, &inc.DetectorKey, &inc.DetectorTarget, &inc.PreviousIncidentID, &inc.CoGroupID, &inc.CoGroupRule,
		&inc.ExpectedKind, &inc.ExpectedRef, &inc.ExpectedLabel, &expectedUntil, &expectedOverdueAt, &inc.HappenedJSON, &inc.TimesReal, &inc.BlamedJSON)
	if err != nil {
		return nil, err
	}
	inc.RootCause, inc.Summary = rootCause.String, summary.String
	inc.StartedAt, _ = time.Parse(time.RFC3339, startedAt)
	inc.CreatedAt, _ = time.Parse(time.RFC3339, createdAt)
	if escalatedAt.Valid {
		t, _ := time.Parse(time.RFC3339, escalatedAt.String)
		inc.EscalatedAt = &t
	}
	if resolvedAt.Valid {
		t, _ := time.Parse(time.RFC3339, resolvedAt.String)
		inc.ResolvedAt = &t
	}
	if expectedUntil.Valid {
		t := ParseStamp(expectedUntil.String)
		inc.ExpectedUntil = &t
	}
	if expectedOverdueAt.Valid {
		t := ParseStamp(expectedOverdueAt.String)
		inc.ExpectedOverdueAt = &t
	}
	// 时长是「异常持续了多久」：仍在异常中的事件按当前时刻动态算；
	// 恢复观察中的事件用进入观察期时记下的值（观察期不算异常时长）
	if inc.ResolvedAt == nil && !(inc.State == "recovery" && inc.DurationS > 0) {
		inc.DurationS = int64(time.Since(inc.StartedAt).Seconds())
	}
	return inc, nil
}

func (d *AIOpsIncidentDialect) ScanEntity(rows *sql.Rows) (*database.AIOpsIncidentEntity, error) {
	e := &database.AIOpsIncidentEntity{}
	err := rows.Scan(&e.IncidentID, &e.EntityKey, &e.EntityType, &e.RLocal, &e.RFinal, &e.Role)
	if err != nil {
		return nil, err
	}
	return e, nil
}

func (d *AIOpsIncidentDialect) ScanTimeline(rows *sql.Rows) (*database.AIOpsIncidentTimeline, error) {
	t := &database.AIOpsIncidentTimeline{}
	var timestamp string
	err := rows.Scan(&t.ID, &t.IncidentID, &timestamp, &t.EventType, &t.EntityKey, &t.Detail, &t.ModelDetail)
	if err != nil {
		return nil, err
	}
	t.Timestamp, _ = time.Parse(time.RFC3339, timestamp)
	return t, nil
}

// ResolvedBefore 要删的事件：早就结束了的。上面还有待核实的方案的先留着，核实之后才删（删了就等于没人核实过却放开了）
const ResolvedBefore = "resolved_at IS NOT NULL AND resolved_at < ? AND id NOT IN (SELECT incident_id FROM action_plans WHERE needs_verification != '')"

func (d *AIOpsIncidentDialect) DeleteResolvedBefore(before time.Time) (string, []any) {
	return "DELETE FROM aiops_incidents WHERE " + ResolvedBefore, []any{UTCStamp(before)}
}

const ImpactCols = `incident_id, cluster_id, entity_key, kind, via, edge, source, first_seen, last_seen, failed_calls, peak_error_pct`

func (d *AIOpsIncidentDialect) SelectImpacts(incidentID string) (string, []any) {
	return `SELECT ` + ImpactCols + ` FROM aiops_incident_impacts WHERE incident_id = ? ORDER BY first_seen, entity_key`,
		[]any{incidentID}
}

func (d *AIOpsIncidentDialect) SelectImpactChecks(incidentID string) (string, []any) {
	return `SELECT source FROM aiops_incident_impact_checks WHERE incident_id = ? ORDER BY source`, []any{incidentID}
}

func (d *AIOpsIncidentDialect) SelectActiveImpacts(clusterID string) (string, []any) {
	return `SELECT i.incident_id, i.cluster_id, i.entity_key, i.kind, i.via, i.edge, i.source, i.first_seen, i.last_seen, i.failed_calls, i.peak_error_pct
		FROM aiops_incident_impacts i JOIN aiops_incidents r ON r.id = i.incident_id
		WHERE i.cluster_id = ? AND r.state IN ('warning', 'incident') ORDER BY i.first_seen, i.incident_id, i.entity_key`,
		[]any{clusterID}
}

func (d *AIOpsIncidentDialect) ScanImpact(rows *sql.Rows) (*database.AIOpsIncidentImpact, error) {
	impact := &database.AIOpsIncidentImpact{}
	var firstSeen, lastSeen string
	var peak sql.NullFloat64
	if err := rows.Scan(&impact.IncidentID, &impact.ClusterID, &impact.EntityKey, &impact.Kind, &impact.Via, &impact.Edge, &impact.Source,
		&firstSeen, &lastSeen, &impact.FailedCalls, &peak); err != nil {
		return nil, err
	}
	impact.FirstSeen, impact.LastSeen = ParseStamp(firstSeen), ParseStamp(lastSeen)
	if peak.Valid {
		v := peak.Float64
		impact.PeakErrorPct = &v
	}
	return impact, nil
}

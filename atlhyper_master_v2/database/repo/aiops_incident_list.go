// aiops_incident_list.go 事件列表：筛选条件拼成查询，列出与计数，按实体列出。

package repo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

// List 按条件查询事件列表
func (r *aiopsIncidentRepo) List(ctx context.Context, opts database.AIOpsIncidentQueryOpts) ([]*database.AIOpsIncident, error) {
	query, args := buildIncidentListQuery(r.dialect.IncidentColumns(""), opts, false)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []*database.AIOpsIncident
	for rows.Next() {
		inc, err := r.dialect.ScanIncident(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, inc)
	}
	return result, rows.Err()
}

// Count 按条件统计事件数量
func (r *aiopsIncidentRepo) Count(ctx context.Context, opts database.AIOpsIncidentQueryOpts) (int, error) {
	query, args := buildIncidentListQuery("", opts, true)
	var count int
	err := r.db.QueryRowContext(ctx, query, args...).Scan(&count)
	if err != nil {
		return 0, err
	}
	return count, nil
}

// isExpected 现在按计划内算的：标了计划内、还没转成正常故障
const isExpected = `(expected_kind != '' AND expected_overdue_at IS NULL)`

// notExpected 接在统计的条件后面：计划内的中断不算进去，转成正常故障后才算
const notExpected = ` AND NOT ` + isExpected

// ListByEntity 查询某个集群里与指定实体相关的事件：主体是其中一个键，或成员实体里有其中一个键
// （几个键 = 同一个实体的几种写法，如服务实体键带环境时加上去掉环境的旧键）；没有键时为空
func (r *aiopsIncidentRepo) ListByEntity(ctx context.Context, clusterID string, entityKeys []string, since time.Time) ([]*database.AIOpsIncident, error) {
	if len(entityKeys) == 0 {
		return nil, nil
	}
	sinceStr := database.Stamp(since)
	in := strings.TrimSuffix(strings.Repeat("?,", len(entityKeys)), ",")
	args := []any{clusterID, sinceStr}
	for _, k := range entityKeys {
		args = append(args, k)
	}
	for _, k := range entityKeys {
		args = append(args, k)
	}
	rows, err := r.db.QueryContext(ctx,
		`SELECT `+r.dialect.IncidentColumns("i.")+`
		FROM aiops_incidents i
		WHERE i.cluster_id = ? AND i.started_at >= ?
			AND (i.subject IN (`+in+`) OR EXISTS (
				SELECT 1 FROM aiops_incident_entities e WHERE e.incident_id = i.id AND e.entity_key IN (`+in+`)))
		ORDER BY i.started_at DESC`,
		args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []*database.AIOpsIncident
	for rows.Next() {
		inc, err := r.dialect.ScanIncident(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, inc)
	}
	return result, rows.Err()
}

// lastActiveExpr 最近一次出问题的时刻：最后一次复发，没复发过为开始时刻（时间都是 UTC 的 RFC 3339 串，按字符串比）
const lastActiveExpr = `COALESCE((SELECT MAX(t.timestamp) FROM aiops_incident_timeline t WHERE t.incident_id = aiops_incidents.id AND t.event_type = 'recurrence'), started_at)`

// buildIncidentListQuery 构建事件列表查询（动态 WHERE 条件）；columns 为方言给出的列清单，只统计数量时不用
func buildIncidentListQuery(columns string, opts database.AIOpsIncidentQueryOpts, countOnly bool) (string, []any) {
	var conditions []string
	var args []any

	if opts.ClusterID != "" {
		conditions = append(conditions, "cluster_id = ?")
		args = append(args, opts.ClusterID)
	}
	if opts.State != "" {
		conditions = append(conditions, "state = ?")
		args = append(args, opts.State)
	}
	if opts.Severity != "" {
		conditions = append(conditions, "severity = ?")
		args = append(args, opts.Severity)
	}
	if !opts.From.IsZero() {
		conditions = append(conditions, "started_at >= ?")
		args = append(args, database.Stamp(opts.From))
	}
	// 按开始时间切的周期左闭右开 [From, To)：正好在分界上的事件只算进后一个周期，相邻周期不重复计数
	if !opts.To.IsZero() {
		conditions = append(conditions, "started_at < ?")
		args = append(args, database.Stamp(opts.To))
	}
	const activeStates, resolvedStates = "state IN ('warning', 'incident')", "state IN ('recovery', 'stable')"
	if opts.ExcludeLinked {
		if opts.Phase == "active" || opts.Unowned {
			// 只看进行中的：源头也在进行中才折叠到它下面。归组只在进行中的事件之间做，源头一进恢复观察，
			// 受影响的那起就解除关联、自己接着进行；这时源头不在这份清单里，再折叠它就哪里都不算了
			conditions = append(conditions, "id NOT IN (SELECT l.incident_id FROM aiops_incident_links l JOIN aiops_incidents r ON r.id = l.root_incident_id WHERE r."+activeStates+")")
			// 同一时刻一起出问题的一组：代表也在进行中才折叠到它下面（代表恢复了、这一起还在进行时单独列出）
			conditions = append(conditions, "NOT (cogroup_id != '' AND cogroup_id != id AND cogroup_id IN (SELECT r.id FROM aiops_incidents r WHERE r."+activeStates+"))")
		} else {
			conditions = append(conditions, "id NOT IN (SELECT incident_id FROM aiops_incident_links)") // 解除了的也算归并过
			conditions = append(conditions, "(cogroup_id = '' OR cogroup_id = id)")
		}
	}
	switch opts.Phase {
	case "active":
		conditions = append(conditions, activeStates)
	case "resolved":
		conditions = append(conditions, resolvedStates)
	}
	if opts.Unowned {
		conditions = append(conditions, activeStates, "id NOT IN (SELECT incident_id FROM incident_owners)", "NOT "+isExpected) // 计划内的中断不需要认领
	}
	switch opts.Expected {
	case database.ExpectedExclude:
		conditions = append(conditions, "NOT "+isExpected)
	case database.ExpectedOnly:
		conditions = append(conditions, isExpected)
	}
	if opts.Open {
		conditions = append(conditions, "state != 'stable'", "resolved_at IS NULL")
	}
	for _, ns := range opts.ExcludeSubjectNamespaces {
		// GLOB 区分大小写：「命名空间/任意/任意」，与按 / 切成三段取第一段同一个口径
		conditions = append(conditions, "subject NOT GLOB ?")
		args = append(args, globLiteral(ns)+"/*/*")
	}
	if opts.Among != nil {
		conditions = append(conditions, "id IN ("+placeholders(len(opts.Among))+")")
		for _, id := range opts.Among {
			args = append(args, id)
		}
	}
	if !opts.RepeatedSince.IsZero() {
		conditions = append(conditions, "(recurrence >= ? OR (cluster_id, subject) IN (SELECT r.cluster_id, r.subject FROM aiops_incidents r WHERE r.started_at >= ? AND NOT (r.expected_kind != '' AND r.expected_overdue_at IS NULL) GROUP BY r.cluster_id, r.subject HAVING COUNT(*) >= ?))")
		args = append(args, opts.RepeatedMin-1, database.Stamp(opts.RepeatedSince), opts.RepeatedMin)
	}
	if opts.PostmortemPending {
		recorded := "id IN (SELECT incident_id FROM incident_postmortems WHERE status IN (" + placeholders(len(opts.PostmortemPendingStatuses)) + "))"
		for _, s := range opts.PostmortemPendingStatuses {
			args = append(args, s)
		}
		pending := recorded
		if len(opts.PostmortemRequiredSeverities) > 0 {
			pending = "(" + recorded + " OR (id NOT IN (SELECT incident_id FROM incident_postmortems) AND severity IN (" + placeholders(len(opts.PostmortemRequiredSeverities)) + ")))"
			for _, s := range opts.PostmortemRequiredSeverities {
				args = append(args, s)
			}
		}
		conditions = append(conditions, resolvedStates, pending, "NOT "+isExpected) // 计划内的中断不需要复盘
	}

	where := ""
	if len(conditions) > 0 {
		where = " WHERE " + strings.Join(conditions, " AND ")
	}

	if countOnly {
		return "SELECT COUNT(*) FROM aiops_incidents" + where, args
	}

	query := `SELECT ` + columns + ` FROM aiops_incidents` + where + ` ORDER BY ` + lastActiveExpr + ` DESC, started_at DESC`

	if opts.Limit > 0 {
		query += fmt.Sprintf(" LIMIT %d", opts.Limit)
		if opts.Offset > 0 {
			query += fmt.Sprintf(" OFFSET %d", opts.Offset)
		}
	}

	return query, args
}

// placeholders n 个 ?，逗号分隔；n 为 0 时给 NULL（IN (NULL) 什么都不匹配）
func placeholders(n int) string {
	if n == 0 {
		return "NULL"
	}
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

// globLiteral 把字符串里 GLOB 的通配符写成字面量（[*] [?] [[]）
func globLiteral(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch r {
		case '*', '?', '[':
			b.WriteByte('[')
			b.WriteRune(r)
			b.WriteByte(']')
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

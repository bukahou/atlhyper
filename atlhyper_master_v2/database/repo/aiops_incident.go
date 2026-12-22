// atlhyper_master_v2/database/repo/aiops_incident.go
// AIOps 事件 Repository 实现
package repo

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

// aiopsIncidentRepo AIOps 事件 Repository 实现
type aiopsIncidentRepo struct {
	db      *sql.DB
	dialect database.AIOpsIncidentDialect
}

// newAIOpsIncidentRepo 创建 AIOps 事件 Repository
func newAIOpsIncidentRepo(db *sql.DB, dialect database.AIOpsIncidentDialect) *aiopsIncidentRepo {
	return &aiopsIncidentRepo{db: db, dialect: dialect}
}

// CreateIncident 创建事件
func (r *aiopsIncidentRepo) CreateIncident(ctx context.Context, inc *database.AIOpsIncident) error {
	query, args := r.dialect.InsertIncident(inc)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// GetByID 按 ID 查询事件
func (r *aiopsIncidentRepo) GetByID(ctx context.Context, id string) (*database.AIOpsIncident, error) {
	query, args := r.dialect.SelectByID(id)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	if !rows.Next() {
		return nil, rows.Err() // 没有行是 nil, nil；读取出错要报出来
	}
	return r.dialect.ScanIncident(rows)
}

// GetFollowing 接在这一起后面另开的那一起；没有为 nil, nil
func (r *aiopsIncidentRepo) GetFollowing(ctx context.Context, id string) (*database.AIOpsIncident, error) {
	query, args := r.dialect.SelectFollowing(id)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Err()
	}
	return r.dialect.ScanIncident(rows)
}

// SetCoGroup 把几起事件记进同一组
func (r *aiopsIncidentRepo) SetCoGroup(ctx context.Context, groupID string, incidentIDs []string) error {
	if len(incidentIDs) == 0 {
		return nil
	}
	query, args := r.dialect.SetCoGroup(groupID, incidentIDs)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// SetCoGroupRule 记下一起事件按副本归组的规则
func (r *aiopsIncidentRepo) SetCoGroupRule(ctx context.Context, incidentID, rule string) error {
	query, args := r.dialect.SetCoGroupRule(incidentID, rule)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// ListCoGroup 一组里的各起，按开立先后
func (r *aiopsIncidentRepo) ListCoGroup(ctx context.Context, groupID string) ([]*database.AIOpsIncident, error) {
	if groupID == "" {
		return nil, nil
	}
	query, args := r.dialect.SelectCoGroup(groupID)
	return r.queryIncidents(ctx, query, args)
}

// ListForCoGroups 启动时放回归组判断要的事件
func (r *aiopsIncidentRepo) ListForCoGroups(ctx context.Context, since time.Time) ([]*database.AIOpsIncident, error) {
	query, args := r.dialect.SelectForCoGroups(since)
	return r.queryIncidents(ctx, query, args)
}

func (r *aiopsIncidentRepo) queryIncidents(ctx context.Context, query string, args []any) ([]*database.AIOpsIncident, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []*database.AIOpsIncident
	for rows.Next() {
		inc, err := r.dialect.ScanIncident(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, inc)
	}
	return out, rows.Err()
}

// SetExpected 改一起计划内的中断的来源编号、名字与截止时刻
func (r *aiopsIncidentRepo) SetExpected(ctx context.Context, id, ref, label string, until time.Time) error {
	query, args := r.dialect.SetExpected(id, ref, label, until)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// MarkExpectedOverdue 计划内的中断转成正常故障
func (r *aiopsIncidentRepo) MarkExpectedOverdue(ctx context.Context, id string, at time.Time) error {
	query, args := r.dialect.MarkExpectedOverdue(id, at)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// UpdateState 更新事件状态（不动严重度）
func (r *aiopsIncidentRepo) UpdateState(ctx context.Context, id, state string) error {
	query, args := r.dialect.UpdateState(id, state)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// RaiseSeverity 抬高峰值严重度与峰值风险（只升不降）
func (r *aiopsIncidentRepo) RaiseSeverity(ctx context.Context, id, severity string, peakRisk float64) error {
	query, args := r.dialect.RaiseSeverity(id, severity, peakRisk)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// MarkEscalated 记下首次升级时间（已有值时不覆盖）
func (r *aiopsIncidentRepo) MarkEscalated(ctx context.Context, id string, escalatedAt time.Time) error {
	query, args := r.dialect.MarkEscalated(id, escalatedAt)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// SetAnomalyDuration 记下异常持续到 endedAt 为止的时长
func (r *aiopsIncidentRepo) SetAnomalyDuration(ctx context.Context, id string, endedAt time.Time) error {
	query, args := r.dialect.SetAnomalyDuration(id, endedAt)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// Resolve 关闭事件（状态、结束时间、关闭原因；严重度保留；时长见方言注释）
func (r *aiopsIncidentRepo) Resolve(ctx context.Context, id string, resolvedAt time.Time, reason string) error {
	query, args := r.dialect.Resolve(id, resolvedAt, reason)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// UpdateRootCause 更新根因实体
func (r *aiopsIncidentRepo) UpdateRootCause(ctx context.Context, id, rootCause string) error {
	query, args := r.dialect.UpdateRootCause(id, rootCause)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// UpdatePeakRisk 更新峰值风险分数（只增不减）
func (r *aiopsIncidentRepo) UpdatePeakRisk(ctx context.Context, id string, peakRisk float64) error {
	query, args := r.dialect.UpdatePeakRisk(id, peakRisk)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// RecordRecurrence 复发的次数、状态与时间线在同一个事务里写：中途失败、或哪一步影响的行数不对（事件不存在或已关闭、
// 时间线没写上）都整体回滚，库里不会出现次数加了、状态没变或没有复发时间线
func (r *aiopsIncidentRepo) RecordRecurrence(ctx context.Context, id, state string, entry *database.AIOpsIncidentTimeline) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	// 先写（拿到写锁）再分辨没写的原因：先读后写的事务在 WAL 下升级写锁时可能直接失败，不等忙等超时
	query, args := r.dialect.Recur(id, state, entry.EventType, entry.Timestamp)
	n, err := execRows(ctx, tx, query, args)
	if err != nil {
		return err
	}
	if n != 1 {
		query, args = r.dialect.CountTimelineAt(id, entry.EventType, entry.Timestamp)
		var recorded int
		if err := tx.QueryRowContext(ctx, query, args...).Scan(&recorded); err != nil {
			return err
		}
		if recorded > 0 {
			return fmt.Errorf("事件 %s: %w", id, database.ErrRecurrenceAlreadyRecorded)
		}
		return fmt.Errorf("事件 %s: %w", id, database.ErrRecurrenceNotApplied)
	}
	query, args = r.dialect.InsertTimeline(entry)
	if n, err = execRows(ctx, tx, query, args); err != nil {
		return err
	}
	if n != 1 {
		return fmt.Errorf("事件 %s: %w", id, database.ErrRecurrenceTimelineNotWritten)
	}
	return tx.Commit()
}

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

// AddEntity 添加受影响实体
func (r *aiopsIncidentRepo) AddEntity(ctx context.Context, entity *database.AIOpsIncidentEntity) error {
	query, args := r.dialect.InsertEntity(entity)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// GetEntities 查询事件关联的实体
func (r *aiopsIncidentRepo) GetEntities(ctx context.Context, incidentID string) ([]*database.AIOpsIncidentEntity, error) {
	query, args := r.dialect.SelectEntities(incidentID)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []*database.AIOpsIncidentEntity
	for rows.Next() {
		e, err := r.dialect.ScanEntity(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, e)
	}
	return result, rows.Err()
}

// AddTimeline 添加时间线事件
func (r *aiopsIncidentRepo) AddTimeline(ctx context.Context, entry *database.AIOpsIncidentTimeline) error {
	query, args := r.dialect.InsertTimeline(entry)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// GetTimeline 查询事件时间线
func (r *aiopsIncidentRepo) GetTimeline(ctx context.Context, incidentID string) ([]*database.AIOpsIncidentTimeline, error) {
	query, args := r.dialect.SelectTimeline(incidentID)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []*database.AIOpsIncidentTimeline
	for rows.Next() {
		t, err := r.dialect.ScanTimeline(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, t)
	}
	return result, rows.Err()
}

// UpsertSignal 累计一条信号记录
func (r *aiopsIncidentRepo) UpsertSignal(ctx context.Context, signal *database.AIOpsIncidentSignal) error {
	query, args := r.dialect.UpsertSignal(signal)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// GetSignals 某个事件的全部信号记录（最高分从高到低）
func (r *aiopsIncidentRepo) GetSignals(ctx context.Context, incidentID string) ([]*database.AIOpsIncidentSignal, error) {
	query, args := r.dialect.SelectSignals(incidentID)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := []*database.AIOpsIncidentSignal{}
	for rows.Next() {
		signal, err := r.dialect.ScanSignal(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, signal)
	}
	return result, rows.Err()
}

// SaveLink 写入或更新一条关联
func (r *aiopsIncidentRepo) SaveLink(ctx context.Context, link *database.AIOpsIncidentLink) error {
	query, args := r.dialect.SaveLink(link)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// UnlinkIncident 解除受影响事件的关联
func (r *aiopsIncidentRepo) UnlinkIncident(ctx context.Context, incidentID string, at time.Time) error {
	query, args := r.dialect.UnlinkIncident(incidentID, at)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// ListActiveLinks 当前有效的关联
func (r *aiopsIncidentRepo) ListActiveLinks(ctx context.Context, clusterID string) ([]*database.AIOpsIncidentLink, error) {
	query, args := r.dialect.SelectActiveLinks(clusterID)
	return r.listLinks(ctx, query, args)
}

// ListEverLinks 曾经有过的关联（含已解除的）
func (r *aiopsIncidentRepo) ListEverLinks(ctx context.Context, clusterID string) ([]*database.AIOpsIncidentLink, error) {
	query, args := r.dialect.SelectEverLinks(clusterID)
	return r.listLinks(ctx, query, args)
}

func (r *aiopsIncidentRepo) listLinks(ctx context.Context, query string, args []any) ([]*database.AIOpsIncidentLink, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := []*database.AIOpsIncidentLink{}
	for rows.Next() {
		link, err := r.dialect.ScanLink(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, link)
	}
	return result, rows.Err()
}

// UpsertImpact 记一个被连带的对象（各项取大）；已有 limit 个对象而它是新的时不插入，stored 为假
func (r *aiopsIncidentRepo) UpsertImpact(ctx context.Context, impact *database.AIOpsIncidentImpact, limit int) (bool, error) {
	query, args := r.dialect.UpsertImpact(impact, limit)
	res, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n > 0, err
}

// MarkImpactChecked 记下这一类证据取到过
func (r *aiopsIncidentRepo) MarkImpactChecked(ctx context.Context, incidentID, source string, at time.Time) error {
	query, args := r.dialect.MarkImpactChecked(incidentID, source, at)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// ListImpacts 一起事件的被连带对象
func (r *aiopsIncidentRepo) ListImpacts(ctx context.Context, incidentID string) ([]*database.AIOpsIncidentImpact, error) {
	query, args := r.dialect.SelectImpacts(incidentID)
	return r.listImpacts(ctx, query, args)
}

// ListActiveImpacts 还在进行的事件的被连带对象
func (r *aiopsIncidentRepo) ListActiveImpacts(ctx context.Context, clusterID string) ([]*database.AIOpsIncidentImpact, error) {
	query, args := r.dialect.SelectActiveImpacts(clusterID)
	return r.listImpacts(ctx, query, args)
}

func (r *aiopsIncidentRepo) listImpacts(ctx context.Context, query string, args []any) ([]*database.AIOpsIncidentImpact, error) {
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []*database.AIOpsIncidentImpact{}
	for rows.Next() {
		impact, err := r.dialect.ScanImpact(rows)
		if err != nil {
			return nil, err
		}
		result = append(result, impact)
	}
	return result, rows.Err()
}

// ListImpactChecks 取到过的证据类别
func (r *aiopsIncidentRepo) ListImpactChecks(ctx context.Context, incidentID string) ([]string, error) {
	query, args := r.dialect.SelectImpactChecks(incidentID)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sources := []string{}
	for rows.Next() {
		var source string
		if err := rows.Scan(&source); err != nil {
			return nil, err
		}
		sources = append(sources, source)
	}
	return sources, rows.Err()
}

// isExpected 现在按计划内算的：标了计划内、还没转成正常故障
const isExpected = `(expected_kind != '' AND expected_overdue_at IS NULL)`

// notExpected 接在统计的条件后面：计划内的中断不算进去，转成正常故障后才算
const notExpected = ` AND NOT ` + isExpected

// GetIncidentStats 获取事件统计信息
func (r *aiopsIncidentRepo) GetIncidentStats(ctx context.Context, clusterID string, since time.Time) (*database.AIOpsIncidentStatsRaw, error) {
	sinceStr := database.Stamp(since)

	// 总事件数
	var totalIncidents int
	err := r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ?`+notExpected,
		clusterID, sinceStr).Scan(&totalIncidents)
	if err != nil {
		return nil, fmt.Errorf("统计总事件数失败: %w", err)
	}

	// 活跃事件数：仍在异常中的（警告 / 事件中）。恢复观察中的事件问题已经消失，不算活跃
	var activeIncidents int
	err = r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ? AND state IN ('warning', 'incident')`+notExpected,
		clusterID, sinceStr).Scan(&activeIncidents)
	if err != nil {
		return nil, fmt.Errorf("统计活跃事件数失败: %w", err)
	}

	// 平均修复时间（MTTR），仅计算已解决的事件；失联关闭的（close_reason = stale，与 aiops.ClosedLost 同一判断）不算恢复
	var mttr sql.NullFloat64
	err = r.db.QueryRowContext(ctx,
		`SELECT AVG(duration_s) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ? AND state = 'stable' AND duration_s > 0 AND close_reason != 'stale'`+notExpected,
		clusterID, sinceStr).Scan(&mttr)
	if err != nil {
		return nil, fmt.Errorf("统计 MTTR 失败: %w", err)
	}

	// 复发事件数
	var recurringCount int
	err = r.db.QueryRowContext(ctx,
		`SELECT COUNT(*) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ? AND recurrence > 0`+notExpected,
		clusterID, sinceStr).Scan(&recurringCount)
	if err != nil {
		return nil, fmt.Errorf("统计复发事件数失败: %w", err)
	}

	// 按严重程度分组统计
	bySeverity := make(map[string]int)
	sevRows, err := r.db.QueryContext(ctx,
		`SELECT severity, COUNT(*) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ?`+notExpected+` GROUP BY severity`,
		clusterID, sinceStr)
	if err != nil {
		return nil, fmt.Errorf("按严重程度统计失败: %w", err)
	}
	defer sevRows.Close()
	for sevRows.Next() {
		var sev string
		var cnt int
		if err := sevRows.Scan(&sev, &cnt); err != nil {
			return nil, err
		}
		bySeverity[sev] = cnt
	}
	if err := sevRows.Err(); err != nil {
		return nil, err
	}

	// 按状态分组统计
	byState := make(map[string]int)
	stateRows, err := r.db.QueryContext(ctx,
		`SELECT state, COUNT(*) FROM aiops_incidents WHERE cluster_id = ? AND started_at >= ?`+notExpected+` GROUP BY state`,
		clusterID, sinceStr)
	if err != nil {
		return nil, fmt.Errorf("按状态统计失败: %w", err)
	}
	defer stateRows.Close()
	for stateRows.Next() {
		var st string
		var cnt int
		if err := stateRows.Scan(&st, &cnt); err != nil {
			return nil, err
		}
		byState[st] = cnt
	}
	if err := stateRows.Err(); err != nil {
		return nil, err
	}

	mttrVal := 0.0
	if mttr.Valid {
		mttrVal = mttr.Float64
	}

	return &database.AIOpsIncidentStatsRaw{
		TotalIncidents:  totalIncidents,
		ActiveIncidents: activeIncidents,
		MTTR:            mttrVal,
		RecurringCount:  recurringCount,
		BySeverity:      bySeverity,
		ByState:         byState,
	}, nil
}

// TopRootCauses 出事件最多的主体。
// 按主体而不是领头实体分组：Pod 重建会换名字，按 Pod 分组会把同一个工作负载拆散
func (r *aiopsIncidentRepo) TopRootCauses(ctx context.Context, clusterID string, since time.Time, limit int) ([]database.AIOpsRootCauseCount, error) {
	sinceStr := database.Stamp(since)
	rows, err := r.db.QueryContext(ctx,
		`SELECT subject, COUNT(*) as cnt FROM aiops_incidents
		WHERE cluster_id = ? AND started_at >= ? AND subject != ''`+notExpected+`
		GROUP BY subject ORDER BY cnt DESC LIMIT ?`,
		clusterID, sinceStr, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var result []database.AIOpsRootCauseCount
	for rows.Next() {
		var rc database.AIOpsRootCauseCount
		if err := rows.Scan(&rc.EntityKey, &rc.Count); err != nil {
			return nil, err
		}
		result = append(result, rc)
	}
	return result, rows.Err()
}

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

// 确保实现了接口
var _ database.AIOpsIncidentRepository = (*aiopsIncidentRepo)(nil)

func (r *aiopsIncidentRepo) DeleteResolvedBefore(ctx context.Context, before time.Time) (int64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }()
	// 没有外键的子表先删（同一个条件），再删事件本身；有外键的随它级联
	at := database.Stamp(before)
	for _, q := range r.dialect.DeleteResolvedChildren() {
		if _, err := tx.ExecContext(ctx, q, at); err != nil {
			return 0, fmt.Errorf("删事件的子表: %w", err)
		}
	}
	query, args := r.dialect.DeleteResolvedBefore(before)
	result, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return 0, err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return 0, err
	}
	return n, tx.Commit()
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

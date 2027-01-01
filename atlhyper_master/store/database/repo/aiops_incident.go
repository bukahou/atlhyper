// atlhyper_master_v2/database/repo/aiops_incident.go
// AIOps 事件 Repository 实现
package repo

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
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

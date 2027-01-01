package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/model_v3/command"
)

type actionPlanRepo struct {
	db       *sql.DB
	dialect  database.ActionPlanDialect
	commands database.CommandDialect // 撤回时与方案写在同一个事务里
	receipts planReceipts            // 写结论时补上刚到的回执
}

func newActionPlanRepo(db *sql.DB, dialect database.ActionPlanDialect, commands database.CommandDialect, receipts planReceipts) *actionPlanRepo {
	return &actionPlanRepo{db: db, dialect: dialect, commands: commands, receipts: receipts}
}

func (r *actionPlanRepo) Create(ctx context.Context, p *database.ActionPlan, first database.ActionPlanStep) error {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback() //nolint:errcheck // 提交成功后回滚是空操作
	q, args := r.dialect.Insert(p)
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		return fmt.Errorf("写方案 %s: %w", p.ID, err)
	}
	first.PlanID = p.ID
	q, args = r.dialect.InsertStep(first)
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		return fmt.Errorf("写方案 %s 的第一步: %w", p.ID, err)
	}
	return tx.Commit()
}

func (r *actionPlanRepo) CreateUnlessOpen(ctx context.Context, p *database.ActionPlan, first database.ActionPlanStep, open []string) (string, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback() //nolint:errcheck // 提交成功后回滚是空操作
	q, args := r.dialect.InsertUnlessOpen(p, open)
	res, err := tx.ExecContext(ctx, q, args...)
	if err != nil {
		return "", fmt.Errorf("写方案 %s: %w", p.ID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return "", err
	}
	if n == 0 {
		var existing string
		q, args = r.dialect.SelectOpenSame(p, open)
		if err := tx.QueryRowContext(ctx, q, args...).Scan(&existing); err != nil {
			return "", fmt.Errorf("找同一对象没结束的方案: %w", err)
		}
		return existing, nil
	}
	first.PlanID = p.ID
	q, args = r.dialect.InsertStep(first)
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		return "", fmt.Errorf("写方案 %s 的第一步: %w", p.ID, err)
	}
	return "", tx.Commit()
}

func (r *actionPlanRepo) Get(ctx context.Context, id string) (*database.ActionPlan, error) {
	q, args := r.dialect.SelectByID(id)
	p, err := r.dialect.ScanPlan(r.db.QueryRowContext(ctx, q, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return p, err
}

func (r *actionPlanRepo) List(ctx context.Context, query database.ActionPlanQuery) ([]*database.ActionPlan, error) {
	q, args := r.dialect.List(query)
	return r.scanPlans(ctx, q, args)
}

func (r *actionPlanRepo) Leftovers(ctx context.Context, query database.ActionPlanLeftoverQuery) ([]*database.ActionPlan, error) {
	q, args := r.dialect.Leftovers(query)
	return r.scanPlans(ctx, q, args)
}

func (r *actionPlanRepo) scanPlans(ctx context.Context, q string, args []any) ([]*database.ActionPlan, error) {
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*database.ActionPlan{}
	for rows.Next() {
		p, err := r.dialect.ScanPlan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (r *actionPlanRepo) Count(ctx context.Context, query database.ActionPlanQuery) (int, error) {
	q, args := r.dialect.Count(query)
	var n int
	err := r.db.QueryRowContext(ctx, q, args...).Scan(&n)
	return n, err
}

func (r *actionPlanRepo) Steps(ctx context.Context, planID string) ([]database.ActionPlanStep, error) {
	q, args := r.dialect.SelectSteps(planID)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []database.ActionPlanStep{}
	for rows.Next() {
		s, err := r.dialect.ScanStep(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func (r *actionPlanRepo) Transition(ctx context.Context, p *database.ActionPlan, from string, step database.ActionPlanStep) (bool, error) {
	return r.Conclude(ctx, p, from, step, nil)
}

func (r *actionPlanRepo) Conclude(ctx context.Context, p *database.ActionPlan, from string, step database.ActionPlanStep, rule database.PlanReceiptRule) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck // 提交成功后回滚是空操作
	q, args := r.dialect.UpdateFrom(p, from)
	return r.transitionIn(ctx, tx, p, step, rule, q, args)
}

// transitionIn 在 tx 里改状态（update 这一条）、追加一步、按 rule 补记已到的回执（nil = 不核对）并提交；影响 0 行时什么都没写、不提交
func (r *actionPlanRepo) transitionIn(ctx context.Context, tx *sql.Tx, p *database.ActionPlan, step database.ActionPlanStep, rule database.PlanReceiptRule, update string, args []any) (bool, error) {
	res, err := tx.ExecContext(ctx, update, args...)
	if err != nil {
		if r.dialect.IsTargetBusy(err) {
			return false, fmt.Errorf("改方案 %s 的状态: %w", p.ID, database.ErrActionPlanTargetBusy)
		}
		return false, fmt.Errorf("改方案 %s 的状态: %w", p.ID, err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	if n == 0 {
		return false, nil // 状态已经不是 from（别人先改了），或附加条件不成立
	}
	step.PlanID = p.ID
	q, args := r.dialect.InsertStep(step)
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		return false, fmt.Errorf("写方案 %s 的一步: %w", p.ID, err)
	}
	if p.NeedsVerification != "" {
		q, args = r.dialect.MarkNeedsVerification(p.ID, p.NeedsVerification)
		if _, err := tx.ExecContext(ctx, q, args...); err != nil {
			return false, fmt.Errorf("标方案 %s 待核实: %w", p.ID, err)
		}
	}
	if rule != nil {
		if err := r.receipts.noteConcluded(ctx, tx, rule, p, step.At); err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}

func (r *actionPlanRepo) TransitionGuarded(ctx context.Context, p *database.ActionPlan, from string, step database.ActionPlanStep, guard database.ActionPlanGuard) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck // 提交成功后回滚是空操作
	q, args := r.dialect.UpdateFromGuarded(p, from, guard)
	ok, err := r.transitionIn(ctx, tx, p, step, nil, q, args)
	if ok || err != nil {
		return ok, err
	}
	return false, r.whyNotWritten(ctx, tx, p, from, guard)
}

// whyNotWritten 带条件的改状态影响 0 行之后（同一个事务里）查是哪一条不成立；状态已不是 from 时为 nil
func (r *actionPlanRepo) whyNotWritten(ctx context.Context, tx *sql.Tx, p *database.ActionPlan, from string, guard database.ActionPlanGuard) error {
	q, args := r.dialect.SelectByID(p.ID)
	now, err := r.dialect.ScanPlan(tx.QueryRowContext(ctx, q, args...))
	if errors.Is(err, sql.ErrNoRows) || (err == nil && now.Status != from) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("重读方案 %s: %w", p.ID, err)
	}
	holds := func(q string, args []any) (bool, error) {
		var hit bool
		err := tx.QueryRowContext(ctx, q, args...).Scan(&hit)
		return hit, err
	}
	if guard.ReportRole != "" {
		newer, err := holds(r.dialect.NewerReport(p.ReportID, guard.ReportRole))
		if err != nil {
			return fmt.Errorf("核对方案 %s 来源的报告: %w", p.ID, err)
		}
		if newer {
			return database.ErrActionPlanReportSuperseded
		}
	}
	if guard.Incident != nil {
		moved, err := holds(r.dialect.IncidentMoved(*guard.Incident))
		if err != nil {
			return fmt.Errorf("核对方案 %s 挂的事件: %w", p.ID, err)
		}
		if moved {
			return database.ErrActionPlanIncidentChanged
		}
	}
	if guard.PreviousVerified {
		unverified, err := holds(r.dialect.PreviousUnverified(p))
		if err != nil {
			return fmt.Errorf("核对方案 %s 的对象上一次核实了没有: %w", p.ID, err)
		}
		if unverified {
			return database.ErrActionPlanPreviousUnverified
		}
	}
	return nil
}

func (r *actionPlanRepo) Verify(ctx context.Context, p *database.ActionPlan, step database.ActionPlanStep, timeline *database.AIOpsIncidentTimeline) (bool, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback() //nolint:errcheck // 提交成功后回滚是空操作
	q, args := r.dialect.ClearNeedsVerification(p)
	cleared, err := changedRow(tx.ExecContext(ctx, q, args...))
	if err != nil || !cleared {
		return false, err
	}
	step.PlanID = p.ID
	q, args = r.dialect.InsertStep(step)
	if _, err := tx.ExecContext(ctx, q, args...); err != nil {
		return false, fmt.Errorf("写方案 %s 的核实: %w", p.ID, err)
	}
	if err := r.receipts.addTimeline(ctx, tx, timeline); err != nil {
		return false, err
	}
	return true, tx.Commit()
}

func (r *actionPlanRepo) Withdraw(ctx context.Context, p *database.ActionPlan, from string, step database.ActionPlanStep, cmdID, reason string) (database.PlanWithdrawal, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return database.PlanStateMoved, err
	}
	defer tx.Rollback() //nolint:errcheck // 提交成功后回滚是空操作
	// 先写指令那一行：与 Agent 取走（Claim）竞争它，只有一个会成
	q, args := r.commands.Revoke(cmdID, reason, step.At)
	revoked, err := changedRow(tx.ExecContext(ctx, q, args...))
	if err != nil {
		return database.PlanStateMoved, fmt.Errorf("撤回指令 %s: %w", cmdID, err)
	}
	if !revoked {
		taken, err := r.commandTaken(ctx, tx, cmdID)
		if err != nil {
			return database.PlanStateMoved, fmt.Errorf("核对指令 %s: %w", cmdID, err)
		}
		if taken {
			return database.PlanCommandTaken, nil
		}
	}
	q, args = r.dialect.UpdateFrom(p, from)
	ok, err := r.transitionIn(ctx, tx, p, step, nil, q, args)
	if err != nil || !ok {
		return database.PlanStateMoved, err
	}
	return database.PlanWithdrawn, nil
}

// commandTaken 没能撤回的指令是不是已经交给过 Agent（执行中、有结论、结果未知）；历史里没有、或确定没执行的不算
func (r *actionPlanRepo) commandTaken(ctx context.Context, tx *sql.Tx, cmdID string) (bool, error) {
	row, err := r.receipts.command(ctx, tx, cmdID)
	return row != nil && !command.NotExecuted(row.Status), err
}

func (r *actionPlanRepo) PlanByCommand(ctx context.Context, cmdID string) (*database.ActionPlan, error) {
	if cmdID == "" {
		return nil, nil
	}
	q, args := r.dialect.SelectByCommand(cmdID)
	p, err := r.dialect.ScanPlan(r.db.QueryRowContext(ctx, q, args...))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return p, err
}

func (r *actionPlanRepo) CountActive(ctx context.Context, clusterID, targetKey string, statuses []string) (int, error) {
	if len(statuses) == 0 {
		return 0, nil
	}
	q, args := r.dialect.CountActive(clusterID, targetKey, statuses)
	var n int
	err := r.db.QueryRowContext(ctx, q, args...).Scan(&n)
	return n, err
}

func (r *actionPlanRepo) DeleteDetachedBefore(ctx context.Context, before time.Time, keep []string) (int64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback() //nolint:errcheck // 提交成功后回滚是空操作
	steps, plans, args := r.dialect.DeleteDetachedBefore(before, keep)
	if _, err := tx.ExecContext(ctx, steps, args...); err != nil {
		return 0, fmt.Errorf("删方案的步骤: %w", err)
	}
	res, err := tx.ExecContext(ctx, plans, args...)
	if err != nil {
		return 0, fmt.Errorf("删方案: %w", err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

func (r *actionPlanRepo) StepsBetween(ctx context.Context, q database.ActionPlanStepQuery) ([]database.ActionPlanStepRow, int64, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 100
	}
	rowsQ, countQ, args := r.dialect.StepsBetween(q)
	var total int64
	if err := r.db.QueryRowContext(ctx, countQ, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("数方案步骤: %w", err)
	}
	rows, err := r.db.QueryContext(ctx, rowsQ, append(args, limit)...)
	if err != nil {
		return nil, 0, fmt.Errorf("读方案步骤: %w", err)
	}
	defer rows.Close()
	out := []database.ActionPlanStepRow{}
	for rows.Next() {
		s, err := r.dialect.ScanStepRow(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, s)
	}
	return out, total, rows.Err()
}

func (r *actionPlanRepo) PlanCommandIDs(ctx context.Context, commandIDs []string) (map[string]bool, error) {
	out := map[string]bool{}
	if len(commandIDs) == 0 {
		return out, nil
	}
	q, args := r.dialect.SelectPlanCommandIDs(commandIDs)
	rows, err := r.db.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("查方案下发的指令: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

var _ database.ActionPlanRepository = (*actionPlanRepo)(nil)

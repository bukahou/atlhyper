// atlhyper_master_v2/database/repo/ai_role_budget.go
// AIRoleBudget Repository 实现
package repo

import (
	"context"
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type aiRoleBudgetRepo struct {
	db      *sql.DB
	dialect database.AIRoleBudgetDialect
}

func newAIRoleBudgetRepo(db *sql.DB, dialect database.AIRoleBudgetDialect) *aiRoleBudgetRepo {
	return &aiRoleBudgetRepo{db: db, dialect: dialect}
}

func (r *aiRoleBudgetRepo) Get(ctx context.Context, role string) (*database.AIRoleBudget, error) {
	query, args := r.dialect.SelectByRole(role)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	if rows.Next() {
		return r.dialect.ScanRow(rows)
	}
	return nil, rows.Err() // 没有行是 nil, nil；读取出错要报出来
}

func (r *aiRoleBudgetRepo) ListAll(ctx context.Context) ([]*database.AIRoleBudget, error) {
	query, args := r.dialect.SelectAll()
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var budgets []*database.AIRoleBudget
	for rows.Next() {
		b, err := r.dialect.ScanRow(rows)
		if err != nil {
			return nil, err
		}
		budgets = append(budgets, b)
	}
	return budgets, nil
}

func (r *aiRoleBudgetRepo) Upsert(ctx context.Context, budget *database.AIRoleBudget) error {
	query, args := r.dialect.Upsert(budget)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *aiRoleBudgetRepo) Delete(ctx context.Context, role string) error {
	query, args := r.dialect.Delete(role)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *aiRoleBudgetRepo) IncrementUsage(ctx context.Context, role string, usage database.AIBudgetUsage) error {
	query, args := r.dialect.IncrementUsage(role, usage)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *aiRoleBudgetRepo) ResetDailyUsage(ctx context.Context, role string, periodStart, now time.Time) (bool, error) {
	query, args := r.dialect.ResetDailyUsage(role, periodStart, now)
	return r.execReset(ctx, query, args)
}

func (r *aiRoleBudgetRepo) ResetMonthlyUsage(ctx context.Context, role string, periodStart, now time.Time) (bool, error) {
	query, args := r.dialect.ResetMonthlyUsage(role, periodStart, now)
	return r.execReset(ctx, query, args)
}

// execReset 执行带周期条件的清零，按影响行数说这次是否清了
func (r *aiRoleBudgetRepo) execReset(ctx context.Context, query string, args []any) (bool, error) {
	res, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return false, err
	}
	return n > 0, nil
}

var _ database.AIRoleBudgetRepository = (*aiRoleBudgetRepo)(nil)

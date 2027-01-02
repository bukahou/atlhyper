// NotifyRuleRepository 实现
package repo

import (
	"context"
	"database/sql"
	"maps"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type notifyRuleRepo struct {
	db      *sql.DB
	dialect database.NotifyRuleDialect
	turns   database.WriteTurnDialect
}

func newNotifyRuleRepo(db *sql.DB, dialect database.NotifyRuleDialect, turns database.WriteTurnDialect) *notifyRuleRepo {
	return &notifyRuleRepo{db: db, dialect: dialect, turns: turns}
}

// Create 新规则排在最后。位置由写进去的那一句自己取，再读回来；加与重排一次只做一个，同时加的两条不会拿到相同的位置
func (r *notifyRuleRepo) Create(ctx context.Context, rule *database.NotifyRule) error {
	return oneAtATime(ctx, r.db, r.turns, turnNotifyRules, func(tx *sql.Tx) error {
		query, args := r.dialect.Insert(rule, time.Now())
		id, err := insertedID(tx.ExecContext(ctx, query, args...))
		if err != nil {
			return err
		}
		query, args = r.dialect.SelectByID(id)
		written, found, err := queryRow(ctx, tx, r.dialect.ScanRow, query, args...)
		if err != nil {
			return err
		}
		if !found {
			return database.ErrNotifyRuleNotFound
		}
		rule.ID, rule.Position, rule.CreatedAt, rule.UpdatedAt = id, written.Position, written.CreatedAt, written.UpdatedAt
		return nil
	})
}

func (r *notifyRuleRepo) Update(ctx context.Context, rule *database.NotifyRule) error {
	now := time.Now()
	query, args := r.dialect.Update(rule, now)
	affected, err := execAffected(ctx, r.db, query, args...)
	if err != nil {
		return err
	}
	if affected == 0 {
		return database.ErrNotifyRuleNotFound
	}
	rule.UpdatedAt = now.UTC().Truncate(time.Second)
	return nil
}

func (r *notifyRuleRepo) Delete(ctx context.Context, id int64) error {
	query, args := r.dialect.Delete(id)
	affected, err := execAffected(ctx, r.db, query, args...)
	if err != nil {
		return err
	}
	if affected == 0 {
		return database.ErrNotifyRuleNotFound
	}
	return nil
}

func (r *notifyRuleRepo) GetByID(ctx context.Context, id int64) (*database.NotifyRule, error) {
	query, args := r.dialect.SelectByID(id)
	rule, found, err := queryRow(ctx, r.db, r.dialect.ScanRow, query, args...)
	if err != nil || !found {
		return nil, err
	}
	return rule, nil
}

func (r *notifyRuleRepo) List(ctx context.Context) ([]*database.NotifyRule, error) {
	query, args := r.dialect.SelectAll()
	return queryRows(ctx, r.db, r.dialect.ScanRow, query, args...)
}

// Reorder 按给定顺序把位置改写为 1、2、3…。先改写再核对：第一条是写，先占住锁再读（见 authSessionRepo.UseRefreshToken），
// 核对之后到提交之前，别人加不了也删不了；核对不上时整个退回
func (r *notifyRuleRepo) Reorder(ctx context.Context, ids []int64) error {
	given := make(map[int64]bool, len(ids))
	for _, id := range ids {
		if given[id] {
			return database.ErrNotifyRuleOrderMismatch
		}
		given[id] = true
	}
	return oneAtATime(ctx, r.db, r.turns, turnNotifyRules, func(tx *sql.Tx) error {
		for index, id := range ids {
			query, args := r.dialect.UpdatePosition(id, index+1)
			if _, err := tx.ExecContext(ctx, query, args...); err != nil {
				return err
			}
		}
		query, args := r.dialect.SelectIDs()
		existing, err := queryMap(ctx, tx, scanMember[int64], query, args...)
		if err != nil {
			return err
		}
		if !maps.Equal(given, existing) {
			return database.ErrNotifyRuleOrderMismatch
		}
		return nil
	})
}

var _ database.NotifyRuleRepository = (*notifyRuleRepo)(nil)

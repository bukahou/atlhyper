// AIMessageRepository 实现
package repo

import (
	"context"
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type aiMessageRepo struct {
	db      *sql.DB
	dialect database.AIMessageDialect
}

func newAIMessageRepo(db *sql.DB, dialect database.AIMessageDialect) *aiMessageRepo {
	return &aiMessageRepo{db: db, dialect: dialect}
}

func (r *aiMessageRepo) Create(ctx context.Context, msg *database.AIMessage) error {
	query, args := r.dialect.Insert(msg)
	result, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	id, _ := result.LastInsertId()
	msg.ID = id
	return nil
}

func (r *aiMessageRepo) ListByConversation(ctx context.Context, convID int64) ([]*database.AIMessage, error) {
	query, args := r.dialect.SelectByConversation(convID)
	return queryRowsOrNil(ctx, r.db, r.dialect.ScanRow, query, args...)
}

func (r *aiMessageRepo) DeleteByConversation(ctx context.Context, convID int64) error {
	query, args := r.dialect.DeleteByConversation(convID)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *aiMessageRepo) ClearToolContentBefore(ctx context.Context, before time.Time) (int64, error) {
	query, args := r.dialect.ClearToolContentBefore(before)
	return execAffected(ctx, r.db, query, args...)
}

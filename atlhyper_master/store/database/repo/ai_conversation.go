// atlhyper_master_v2/database/repo/ai_conversation.go
// AIConversationRepository 实现
package repo

import (
	"context"
	"database/sql"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type aiConversationRepo struct {
	db      *sql.DB
	dialect database.AIConversationDialect
}

func newAIConversationRepo(db *sql.DB, dialect database.AIConversationDialect) *aiConversationRepo {
	return &aiConversationRepo{db: db, dialect: dialect}
}

func (r *aiConversationRepo) Create(ctx context.Context, conv *database.AIConversation) error {
	query, args := r.dialect.Insert(conv)
	result, err := r.db.ExecContext(ctx, query, args...)
	if err != nil {
		return err
	}
	id, _ := result.LastInsertId()
	conv.ID = id
	return nil
}

func (r *aiConversationRepo) RecordActivity(ctx context.Context, id int64, usage database.AIConversationUsage, at time.Time) error {
	query, args := r.dialect.RecordActivity(id, usage, at)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *aiConversationRepo) Delete(ctx context.Context, id int64) error {
	query, args := r.dialect.Delete(id)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

func (r *aiConversationRepo) GetByID(ctx context.Context, id int64) (*database.AIConversation, error) {
	query, args := r.dialect.SelectByID(id)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	if !rows.Next() {
		return nil, rows.Err() // 没有行是 nil, nil；读取出错要报出来
	}
	return r.dialect.ScanRow(rows)
}

func (r *aiConversationRepo) ListByUser(ctx context.Context, userID int64, limit, offset int) ([]*database.AIConversation, error) {
	query, args := r.dialect.SelectByUser(userID, limit, offset)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var convs []*database.AIConversation
	for rows.Next() {
		conv, err := r.dialect.ScanRow(rows)
		if err != nil {
			return nil, err
		}
		convs = append(convs, conv)
	}
	return convs, rows.Err()
}

// DeleteInactiveBefore 两条删除在同一个事务里（先删消息再删对话），返回删了几个对话
func (r *aiConversationRepo) DeleteInactiveBefore(ctx context.Context, before time.Time) (int64, error) {
	tx, err := r.db.BeginTx(ctx, nil)
	if err != nil {
		return 0, err
	}
	defer func() { _ = tx.Rollback() }() // 提交后再回滚是空操作
	delMessages, delConversations := r.dialect.DeleteInactiveBefore()
	at := database.Stamp(before)
	if _, err := tx.ExecContext(ctx, delMessages, at); err != nil {
		return 0, err
	}
	res, err := tx.ExecContext(ctx, delConversations, at)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	if err != nil {
		return 0, err
	}
	return n, tx.Commit()
}

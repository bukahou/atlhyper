package repo

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type aiToolStatsRepo struct {
	db      *sql.DB
	dialect database.AIToolStatsDialect
}

func newAIToolStatsRepo(db *sql.DB, dialect database.AIToolStatsDialect) *aiToolStatsRepo {
	return &aiToolStatsRepo{db: db, dialect: dialect}
}

func (r *aiToolStatsRepo) CountToolCalls(ctx context.Context, q database.AuditToolCallQuery) ([]database.AuditToolCallCount, error) {
	query, args := r.dialect.CountToolCalls(q)
	rows, err := r.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("数审计里的工具调用: %w", err)
	}
	defer rows.Close()
	out := []database.AuditToolCallCount{}
	for rows.Next() {
		var c database.AuditToolCallCount
		if err := rows.Scan(&c.Path, &c.Code, &c.DurationMs, &c.Count, &c.ResultChars, &c.Sized); err != nil {
			return nil, fmt.Errorf("读审计里的工具调用: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *aiToolStatsRepo) SumReusedConclusions(ctx context.Context, clusterID, eventType, skipReason string, since, until time.Time) (database.ReusedConclusions, error) {
	query, args := r.dialect.SumReusedConclusions(clusterID, eventType, skipReason, since, until)
	var out database.ReusedConclusions
	if err := r.db.QueryRowContext(ctx, query, args...).Scan(&out.Count, &out.Tokens); err != nil {
		return database.ReusedConclusions{}, fmt.Errorf("数沿用上一份结论的次数: %w", err)
	}
	return out, nil
}

var _ database.AIToolStatsRepository = (*aiToolStatsRepo)(nil)

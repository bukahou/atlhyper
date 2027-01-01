package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// SetRecovery 记下（覆盖）一起事件的服务恢复时刻
func (r *aiopsIncidentRepo) SetRecovery(ctx context.Context, rec *database.AIOpsIncidentRecovery) error {
	query, args := r.dialect.UpsertRecovery(rec)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// DeleteRecovery 删掉一起事件记下的服务恢复时刻（没有时不报错）
func (r *aiopsIncidentRepo) DeleteRecovery(ctx context.Context, incidentID string) error {
	query, args := r.dialect.DeleteRecovery(incidentID)
	_, err := r.db.ExecContext(ctx, query, args...)
	return err
}

// GetRecovery 一起事件记下的服务恢复时刻；没记下时 found = false。存下的时刻读不出时报错（不当成没记下）
func (r *aiopsIncidentRepo) GetRecovery(ctx context.Context, incidentID string) (*database.AIOpsIncidentRecovery, bool, error) {
	query, args := r.dialect.SelectRecovery(incidentID)
	var at, basis string
	err := r.db.QueryRowContext(ctx, query, args...).Scan(&at, &basis)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	parsed, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return nil, false, fmt.Errorf("事件 %s 记下的服务恢复时刻读不出: %w", incidentID, err)
	}
	return &database.AIOpsIncidentRecovery{IncidentID: incidentID, At: parsed.UTC(), Basis: basis}, true, nil
}

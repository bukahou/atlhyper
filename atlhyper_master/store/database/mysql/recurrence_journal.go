package mysql

import (
	"context"
	"database/sql"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// recurrenceJournal 放在主库里的复发日志（pending_recurrences）：用主库的连接，没有自己的要关
type recurrenceJournal struct{ db *sql.DB }

var _ database.RecurrenceJournal = recurrenceJournal{}

func (j recurrenceJournal) RecordPending(ctx context.Context, p database.PendingRecurrence) error {
	_, err := j.db.ExecContext(ctx, `INSERT INTO pending_recurrences
		(incident_id, recurred_at, state, event_type, entity_key, detail, journaled_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		p.IncidentID, database.Stamp(p.RecurredAt), p.State, p.EventType, p.EntityKey, p.Detail, database.Stamp(p.JournaledAt))
	if violatesUnique(err) {
		return nil // 这次复发已经记过
	}
	return err
}

func (j recurrenceJournal) ClearPending(ctx context.Context, incidentID string, recurredAt time.Time) error {
	_, err := j.db.ExecContext(ctx, `DELETE FROM pending_recurrences WHERE incident_id = ? AND recurred_at = ?`,
		incidentID, database.Stamp(recurredAt))
	return err
}

func (j recurrenceJournal) ListPending(ctx context.Context) ([]database.PendingRecurrence, error) {
	rows, err := j.db.QueryContext(ctx, `SELECT incident_id, recurred_at, state, event_type, entity_key, detail, journaled_at
		FROM pending_recurrences ORDER BY journaled_at, recorded`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []database.PendingRecurrence
	for rows.Next() {
		var p database.PendingRecurrence
		var recurredAt, journaledAt string
		if err := rows.Scan(&p.IncidentID, &recurredAt, &p.State, &p.EventType, &p.EntityKey, &p.Detail, &journaledAt); err != nil {
			return nil, err
		}
		if p.RecurredAt, err = time.Parse(time.RFC3339, recurredAt); err != nil {
			return nil, fmt.Errorf("复发日志里事件 %s 的复发时刻读不出: %w", p.IncidentID, err)
		}
		if p.JournaledAt, err = time.Parse(time.RFC3339, journaledAt); err != nil {
			return nil, fmt.Errorf("复发日志里事件 %s 的记下时刻读不出: %w", p.IncidentID, err)
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (recurrenceJournal) Close() error { return nil }

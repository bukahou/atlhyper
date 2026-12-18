package sqlite

import (
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type incidentOwnerDialect struct{}

func (d *incidentOwnerDialect) Select(id string) (string, []any) {
	return `SELECT incident_id, user_id, name, claimed_at, awaiting FROM incident_owners WHERE incident_id = ?`, []any{id}
}

func (d *incidentOwnerDialect) SelectMany(ids []string) (string, []any) {
	args := make([]any, len(ids))
	for i, id := range ids {
		args[i] = id
	}
	return `SELECT incident_id, user_id, name, claimed_at, awaiting FROM incident_owners WHERE incident_id IN (` +
		strings.TrimSuffix(strings.Repeat("?,", len(ids)), ",") + `)`, args
}

func (d *incidentOwnerDialect) Upsert(o *database.IncidentOwner) (string, []any) {
	return `INSERT INTO incident_owners (incident_id, user_id, name, claimed_at, awaiting) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(incident_id) DO UPDATE SET user_id = excluded.user_id, name = excluded.name, claimed_at = excluded.claimed_at, awaiting = excluded.awaiting`,
		[]any{o.IncidentID, o.UserID, o.Name, utcStamp(o.ClaimedAt), o.Awaiting}
}

func (d *incidentOwnerDialect) Delete(id string) (string, []any) {
	return `DELETE FROM incident_owners WHERE incident_id = ?`, []any{id}
}

func (d *incidentOwnerDialect) ScanRow(row interface{ Scan(...any) error }) (*database.IncidentOwner, error) {
	o := &database.IncidentOwner{}
	var at string
	if err := row.Scan(&o.IncidentID, &o.UserID, &o.Name, &at, &o.Awaiting); err != nil {
		return nil, err
	}
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return nil, fmt.Errorf("事件 %s 处理人的认领时间 %q: %w", o.IncidentID, at, err)
	}
	o.ClaimedAt = t
	return o, nil
}

var _ database.IncidentOwnerDialect = (*incidentOwnerDialect)(nil)

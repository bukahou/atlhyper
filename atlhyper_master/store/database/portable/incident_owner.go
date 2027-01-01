package portable

import (
	"database/sql"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type IncidentOwnerDialect struct{}

func (d *IncidentOwnerDialect) Select(id string) (string, []any) {
	return `SELECT incident_id, user_id, name, claimed_at, awaiting FROM incident_owners WHERE incident_id = ?`, []any{id}
}

func (d *IncidentOwnerDialect) ScanOwnership(row interface{ Scan(...any) error }) (string, database.IncidentOwnership, error) {
	var id string
	var out database.IncidentOwnership
	var userID sql.NullInt64
	var name, claimedAt sql.NullString
	var awaiting sql.NullBool
	if err := row.Scan(&id, &out.Version, &userID, &name, &claimedAt, &awaiting); err != nil || !userID.Valid {
		return id, out, err
	}
	at, err := ownerClaimedAt(id, claimedAt.String)
	if err != nil {
		return id, out, err
	}
	out.Owner = &database.IncidentOwner{IncidentID: id, UserID: userID.Int64, Name: name.String, ClaimedAt: at, Awaiting: awaiting.Bool}
	return id, out, nil
}

func (d *IncidentOwnerDialect) Delete(id string) (string, []any) {
	return `DELETE FROM incident_owners WHERE incident_id = ?`, []any{id}
}

func (d *IncidentOwnerDialect) ScanRow(row interface{ Scan(...any) error }) (*database.IncidentOwner, error) {
	o := &database.IncidentOwner{}
	var at string
	if err := row.Scan(&o.IncidentID, &o.UserID, &o.Name, &at, &o.Awaiting); err != nil {
		return nil, err
	}
	t, err := ownerClaimedAt(o.IncidentID, at)
	if err != nil {
		return nil, err
	}
	o.ClaimedAt = t
	return o, nil
}

func ownerClaimedAt(incidentID, at string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return time.Time{}, fmt.Errorf("事件 %s 处理人的认领时间 %q: %w", incidentID, at, err)
	}
	return t, nil
}

// OwnerActiveStates 能改处理人的事件状态（进行中）：与 aiops.StateWarning / StateIncident 同一个口径
var OwnerActiveStates = []string{"warning", "incident"}

func (d *IncidentOwnerDialect) SelectIncidentState(incidentID string) (string, []any) {
	return `SELECT state FROM aiops_incidents WHERE id = ?`, []any{incidentID}
}

func (d *IncidentOwnerDialect) IncidentActive(state string) bool {
	return slices.Contains(OwnerActiveStates, state)
}

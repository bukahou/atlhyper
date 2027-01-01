package portable

import (
	"database/sql"
	"strings"

	"AtlHyper/atlhyper_master/store/database"
)

type MachineItemDialect struct{}

func (d *MachineItemDialect) SelectLive(kinds []string) (string, []any) {
	args := make([]any, len(kinds))
	for i, kind := range kinds {
		args[i] = kind
	}
	return `SELECT i.machine_id, i.kind, i.name, i.owner, i.quiet, i.seen_at, i.state
		FROM machine_items i JOIN machines m ON m.id = i.machine_id AND m.revoked_at IS NULL
		WHERE i.kind IN (?` + strings.Repeat(", ?", len(kinds)-1) + `) ORDER BY i.machine_id, i.kind, i.name, i.owner`, args
}

func (d *MachineItemDialect) ScanRow(rows *sql.Rows) (*database.MachineItem, error) {
	item, seenAt := &database.MachineItem{}, ""
	if err := rows.Scan(&item.MachineID, &item.Kind, &item.Name, &item.Owner, &item.Quiet, &seenAt, &item.State); err != nil {
		return nil, err
	}
	item.SeenAt = ParseStamp(seenAt)
	return item, nil
}

func (d *MachineItemDialect) UpdateQuiet(ref database.MachineItemRef, quiet bool) (string, []any) {
	return `UPDATE machine_items SET quiet = ? WHERE machine_id = ? AND kind = ? AND name = ? AND owner = ?`,
		[]any{BoolToInt(quiet), ref.MachineID, ref.Kind, ref.Name, ref.Owner}
}

func (d *MachineItemDialect) Delete(ref database.MachineItemRef) (string, []any) {
	return `DELETE FROM machine_items WHERE machine_id = ? AND kind = ? AND name = ? AND owner = ?`, []any{ref.MachineID, ref.Kind, ref.Name, ref.Owner}
}

package sqlite

import (
	"database/sql"
	"strings"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

// MachineItem 见 database.Dialect
func (d *Dialect) MachineItem() database.MachineItemDialect { return &machineItemDialect{} }

type machineItemDialect struct{}

func (d *machineItemDialect) SelectLive(kinds []string) (string, []any) {
	args := make([]any, len(kinds))
	for i, kind := range kinds {
		args[i] = kind
	}
	return `SELECT i.machine_id, i.kind, i.name, i.owner, i.quiet, i.seen_at, i.state
		FROM machine_items i JOIN machines m ON m.id = i.machine_id AND m.revoked_at IS NULL
		WHERE i.kind IN (?` + strings.Repeat(", ?", len(kinds)-1) + `) ORDER BY i.machine_id, i.kind, i.name, i.owner`, args
}

func (d *machineItemDialect) ScanRow(rows *sql.Rows) (*database.MachineItem, error) {
	item, seenAt := &database.MachineItem{}, ""
	if err := rows.Scan(&item.MachineID, &item.Kind, &item.Name, &item.Owner, &item.Quiet, &seenAt, &item.State); err != nil {
		return nil, err
	}
	item.SeenAt = portable.ParseStamp(seenAt)
	return item, nil
}

func (d *machineItemDialect) Upsert(item *database.MachineItem) (string, []any) {
	return `INSERT INTO machine_items (machine_id, kind, name, owner, seen_at, state) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (machine_id, kind, name, owner) DO UPDATE SET seen_at = excluded.seen_at, state = excluded.state`,
		[]any{item.MachineID, item.Kind, item.Name, item.Owner, portable.UTCStamp(item.SeenAt), item.State}
}

func (d *machineItemDialect) UpdateQuiet(ref database.MachineItemRef, quiet bool) (string, []any) {
	return `UPDATE machine_items SET quiet = ? WHERE machine_id = ? AND kind = ? AND name = ? AND owner = ?`,
		[]any{portable.BoolToInt(quiet), ref.MachineID, ref.Kind, ref.Name, ref.Owner}
}

func (d *machineItemDialect) Delete(ref database.MachineItemRef) (string, []any) {
	return `DELETE FROM machine_items WHERE machine_id = ? AND kind = ? AND name = ? AND owner = ?`, []any{ref.MachineID, ref.Kind, ref.Name, ref.Owner}
}

var _ database.MachineItemDialect = (*machineItemDialect)(nil)

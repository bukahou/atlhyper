package sqlite

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type machineItemDialect struct{ portable.MachineItemDialect }

// MachineItem 见 database.Dialect
func (d *Dialect) MachineItem() database.MachineItemDialect { return &machineItemDialect{} }

func (d *machineItemDialect) Upsert(item *database.MachineItem) (string, []any) {
	return `INSERT INTO machine_items (machine_id, kind, name, owner, seen_at, state) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT (machine_id, kind, name, owner) DO UPDATE SET seen_at = excluded.seen_at, state = excluded.state`,
		[]any{item.MachineID, item.Kind, item.Name, item.Owner, portable.UTCStamp(item.SeenAt), item.State}
}

var _ database.MachineItemDialect = (*machineItemDialect)(nil)

package sqlite

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type entryComponentDialect struct{ portable.EntryComponentDialect }

// EntryComponent 见 database.Dialect
func (d *Dialect) EntryComponent() database.EntryComponentDialect { return &entryComponentDialect{} }

func (d *entryComponentDialect) Insert(c *database.EntryComponent, limit int) (string, []any) {
	return `INSERT INTO cluster_entry_components (cluster_id, namespace, kind, name, note, created_by, created_at)
		SELECT ?, ?, ?, ?, ?, ?, ?
		WHERE (SELECT COUNT(*) FROM cluster_entry_components WHERE cluster_id = ?) < ?
			AND NOT EXISTS (SELECT 1 FROM cluster_entry_components WHERE cluster_id = ? AND namespace = ? AND kind = ? AND name = ?)`,
		[]any{c.ClusterID, c.Namespace, c.Kind, c.Name, c.Note, c.CreatedBy, portable.UTCStamp(c.CreatedAt), c.ClusterID, limit, c.ClusterID, c.Namespace, c.Kind, c.Name}
}

var _ database.EntryComponentDialect = (*entryComponentDialect)(nil)

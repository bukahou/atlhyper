package portable

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type entryComponentDialect struct{}

func (Dialect) EntryComponent() database.EntryComponentDialect { return &entryComponentDialect{} }

const entryComponentColumns = `id, cluster_id, namespace, kind, name, note, created_by, created_at`

func (d *entryComponentDialect) SelectByCluster(clusterID string) (string, []any) {
	return `SELECT ` + entryComponentColumns + ` FROM cluster_entry_components WHERE cluster_id = ?
		ORDER BY namespace, kind, name`, []any{clusterID}
}

func (d *entryComponentDialect) Exists(c *database.EntryComponent) (string, []any) {
	return `SELECT COUNT(*) FROM cluster_entry_components WHERE cluster_id = ? AND namespace = ? AND kind = ? AND name = ?`,
		[]any{c.ClusterID, c.Namespace, c.Kind, c.Name}
}

func (d *entryComponentDialect) Insert(c *database.EntryComponent, limit int) (string, []any) {
	return `INSERT INTO cluster_entry_components (cluster_id, namespace, kind, name, note, created_by, created_at)
		SELECT ?, ?, ?, ?, ?, ?, ?
		WHERE (SELECT COUNT(*) FROM cluster_entry_components WHERE cluster_id = ?) < ?
			AND NOT EXISTS (SELECT 1 FROM cluster_entry_components WHERE cluster_id = ? AND namespace = ? AND kind = ? AND name = ?)`,
		[]any{c.ClusterID, c.Namespace, c.Kind, c.Name, c.Note, c.CreatedBy, UTCStamp(c.CreatedAt), c.ClusterID, limit, c.ClusterID, c.Namespace, c.Kind, c.Name}
}

func (d *entryComponentDialect) Delete(clusterID string, id int64) (string, []any) {
	return `DELETE FROM cluster_entry_components WHERE cluster_id = ? AND id = ?`, []any{clusterID, id}
}

func (d *entryComponentDialect) ScanRow(row interface{ Scan(...any) error }) (*database.EntryComponent, error) {
	c := &database.EntryComponent{}
	var at string
	if err := row.Scan(&c.ID, &c.ClusterID, &c.Namespace, &c.Kind, &c.Name, &c.Note, &c.CreatedBy, &at); err != nil {
		return nil, err
	}
	parsed, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return nil, fmt.Errorf("cluster_entry_components 的 created_at %q: %w", at, err)
	}
	c.CreatedAt = parsed
	return c, nil
}

var _ database.EntryComponentDialect = (*entryComponentDialect)(nil)

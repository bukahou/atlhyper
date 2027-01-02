package portable

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// EntryComponentDialect 写法通用的语句。数条数、查重与写在一句里的那条（Insert）各种数据库自己写
type EntryComponentDialect struct{}

const entryComponentColumns = `id, cluster_id, namespace, kind, name, note, created_by, created_at`

func (d *EntryComponentDialect) SelectByCluster(clusterID string) (string, []any) {
	return `SELECT ` + entryComponentColumns + ` FROM cluster_entry_components WHERE cluster_id = ?
		ORDER BY namespace, kind, name`, []any{clusterID}
}

func (d *EntryComponentDialect) Exists(c *database.EntryComponent) (string, []any) {
	return `SELECT COUNT(*) FROM cluster_entry_components WHERE cluster_id = ? AND namespace = ? AND kind = ? AND name = ?`,
		[]any{c.ClusterID, c.Namespace, c.Kind, c.Name}
}

func (d *EntryComponentDialect) Delete(clusterID string, id int64) (string, []any) {
	return `DELETE FROM cluster_entry_components WHERE cluster_id = ? AND id = ?`, []any{clusterID, id}
}

func (d *EntryComponentDialect) ScanRow(row interface{ Scan(...any) error }) (*database.EntryComponent, error) {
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

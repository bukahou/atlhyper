package sqlite

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type capacityResultDialect struct{}

func (d *Dialect) CapacityResult() database.CapacityResultDialect { return &capacityResultDialect{} }

const capacityResultColumns = `cluster_id, kind, key, computed_at, result_json`

func (d *capacityResultDialect) Upsert(r *database.CapacityResult) (string, []any) {
	return `INSERT INTO capacity_results (` + capacityResultColumns + `) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(cluster_id, kind, key) DO UPDATE SET computed_at = excluded.computed_at, result_json = excluded.result_json`,
		[]any{r.ClusterID, r.Kind, r.Key, portable.UTCStamp(r.ComputedAt), r.ResultJSON}
}

func (d *capacityResultDialect) List(clusterID, kind string) (string, []any) {
	return `SELECT ` + capacityResultColumns + ` FROM capacity_results WHERE cluster_id = ? AND kind = ? ORDER BY key`, []any{clusterID, kind}
}

func (d *capacityResultDialect) Get(clusterID, kind, key string) (string, []any) {
	return `SELECT ` + capacityResultColumns + ` FROM capacity_results WHERE cluster_id = ? AND kind = ? AND key = ?`, []any{clusterID, kind, key}
}

func (d *capacityResultDialect) Delete(clusterID, kind, key string) (string, []any) {
	return `DELETE FROM capacity_results WHERE cluster_id = ? AND kind = ? AND key = ?`, []any{clusterID, kind, key}
}

func (d *capacityResultDialect) ScanRow(row interface{ Scan(...any) error }) (*database.CapacityResult, error) {
	r := &database.CapacityResult{}
	var at string
	if err := row.Scan(&r.ClusterID, &r.Kind, &r.Key, &at, &r.ResultJSON); err != nil {
		return nil, err
	}
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return nil, fmt.Errorf("capacity_results 的 computed_at %q: %w", at, err)
	}
	r.ComputedAt = t
	return r, nil
}

var _ database.CapacityResultDialect = (*capacityResultDialect)(nil)

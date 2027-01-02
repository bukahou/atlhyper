package mysql

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type capacityResultDialect struct{ portable.CapacityResultDialect }

func (d *Dialect) CapacityResult() database.CapacityResultDialect { return &capacityResultDialect{} }

const capacityResultColumns = `cluster_id, kind, ` + keyColumn + `, computed_at, result_json`

func (d *capacityResultDialect) Upsert(r *database.CapacityResult) (string, []any) {
	return `INSERT INTO capacity_results (` + capacityResultColumns + `) VALUES (?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE computed_at = VALUES(computed_at), result_json = VALUES(result_json)`,
		[]any{r.ClusterID, r.Kind, r.Key, portable.UTCStamp(r.ComputedAt), r.ResultJSON}
}

func (d *capacityResultDialect) List(clusterID, kind string) (string, []any) {
	return `SELECT ` + capacityResultColumns + ` FROM capacity_results WHERE cluster_id = ? AND kind = ? ORDER BY ` + keyColumn + ``, []any{clusterID, kind}
}

func (d *capacityResultDialect) Get(clusterID, kind, key string) (string, []any) {
	return `SELECT ` + capacityResultColumns + ` FROM capacity_results WHERE cluster_id = ? AND kind = ? AND ` + keyColumn + ` = ?`, []any{clusterID, kind, key}
}

func (d *capacityResultDialect) Delete(clusterID, kind, key string) (string, []any) {
	return `DELETE FROM capacity_results WHERE cluster_id = ? AND kind = ? AND ` + keyColumn + ` = ?`, []any{clusterID, kind, key}
}

var _ database.CapacityResultDialect = (*capacityResultDialect)(nil)

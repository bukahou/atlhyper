// atlhyper_master_v2/database/sqlite/aiops_baseline.go
// AIOps 基线状态 SQLite 方言实现
package sqlite

import (
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
)

// aIOpsBaselineDialect AIOps 基线 SQLite 方言
type aIOpsBaselineDialect struct{}

// Upsert 插入或更新基线状态
func (d *aIOpsBaselineDialect) Upsert(state *database.AIOpsBaselineState) (string, []any) {
	var ema, variance, since any
	if c := state.Clean; c != nil {
		ema, variance, since = c.EMA, c.Variance, c.Since
	}
	return `INSERT INTO aiops_baseline_states (cluster_id, entity_key, metric_name, ema, variance, count, updated_at, clean_ema, clean_variance, clean_since)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(cluster_id, entity_key, metric_name) DO UPDATE SET
			ema = excluded.ema,
			variance = excluded.variance,
			count = excluded.count,
			updated_at = excluded.updated_at,
			clean_ema = excluded.clean_ema,
			clean_variance = excluded.clean_variance,
			clean_since = excluded.clean_since`,
		[]any{state.ClusterID, state.EntityKey, state.MetricName, state.EMA, state.Variance, state.Count, state.UpdatedAt, ema, variance, since}
}

// SelectAll 查询所有基线状态
func (d *aIOpsBaselineDialect) SelectAll() (string, []any) {
	return `SELECT cluster_id, entity_key, metric_name, ema, variance, count, updated_at, clean_ema, clean_variance, clean_since FROM aiops_baseline_states`, nil
}

// DeleteEntity 删除某个集群里一个实体的全部基线行
func (d *aIOpsBaselineDialect) DeleteEntity(clusterID, entityKey string) (string, []any) {
	return `DELETE FROM aiops_baseline_states WHERE cluster_id = ? AND entity_key = ?`, []any{clusterID, entityKey}
}

// ScanRow 扫描基线状态行
func (d *aIOpsBaselineDialect) ScanRow(rows *sql.Rows) (*database.AIOpsBaselineState, error) {
	s := &database.AIOpsBaselineState{}
	var ema, variance sql.NullFloat64
	var since sql.NullInt64
	err := rows.Scan(&s.ClusterID, &s.EntityKey, &s.MetricName, &s.EMA, &s.Variance, &s.Count, &s.UpdatedAt, &ema, &variance, &since)
	if err != nil {
		return nil, err
	}
	if ema.Valid {
		s.Clean = &database.AIOpsCleanBaseline{EMA: ema.Float64, Variance: variance.Float64, Since: since.Int64}
	}
	return s, nil
}

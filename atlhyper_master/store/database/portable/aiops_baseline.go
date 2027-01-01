// AIOps 基线状态里写法通用的语句
package portable

import (
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
)

// AIOpsBaselineDialect AIOps 基线
type AIOpsBaselineDialect struct{}

// SelectAll 查询所有基线状态
func (d *AIOpsBaselineDialect) SelectAll() (string, []any) {
	return `SELECT cluster_id, entity_key, metric_name, ema, variance, count, updated_at, clean_ema, clean_variance, clean_since FROM aiops_baseline_states`, nil
}

// DeleteEntity 删除某个集群里一个实体的全部基线行
func (d *AIOpsBaselineDialect) DeleteEntity(clusterID, entityKey string) (string, []any) {
	return `DELETE FROM aiops_baseline_states WHERE cluster_id = ? AND entity_key = ?`, []any{clusterID, entityKey}
}

// ScanRow 扫描基线状态行
func (d *AIOpsBaselineDialect) ScanRow(rows *sql.Rows) (*database.AIOpsBaselineState, error) {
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

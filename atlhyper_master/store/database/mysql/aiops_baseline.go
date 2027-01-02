// AIOps 基线状态 MySQL 方言实现
package mysql

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type aIOpsBaselineDialect struct{ portable.AIOpsBaselineDialect }

// Upsert 插入或更新基线状态
func (d *aIOpsBaselineDialect) Upsert(state *database.AIOpsBaselineState) (string, []any) {
	var ema, variance, since any
	if c := state.Clean; c != nil {
		ema, variance, since = c.EMA, c.Variance, c.Since
	}
	return `INSERT INTO aiops_baseline_states (cluster_id, entity_key, metric_name, ema, variance, count, updated_at, clean_ema, clean_variance, clean_since)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE
			ema = VALUES(ema),
			variance = VALUES(variance),
			count = VALUES(count),
			updated_at = VALUES(updated_at),
			clean_ema = VALUES(clean_ema),
			clean_variance = VALUES(clean_variance),
			clean_since = VALUES(clean_since)`,
		[]any{state.ClusterID, state.EntityKey, state.MetricName, state.EMA, state.Variance, state.Count, state.UpdatedAt, ema, variance, since}
}

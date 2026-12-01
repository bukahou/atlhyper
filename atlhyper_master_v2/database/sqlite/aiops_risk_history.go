package sqlite

import (
	"database/sql"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

type aiopsRiskHistoryDialect struct{}

func (d *aiopsRiskHistoryDialect) Upsert(clusterID string, at time.Time, score float64) (string, []any) {
	return `INSERT INTO aiops_risk_history (cluster_id, at, score) VALUES (?, ?, ?)
		ON CONFLICT(cluster_id, at) DO UPDATE SET score = excluded.score`, []any{clusterID, utcStamp(at), score}
}

func (d *aiopsRiskHistoryDialect) ListSince(clusterID string, since time.Time) (string, []any) {
	return "SELECT at, score FROM aiops_risk_history WHERE cluster_id = ? AND at >= ? ORDER BY at", []any{clusterID, utcStamp(since)}
}

func (d *aiopsRiskHistoryDialect) DeleteBefore(before time.Time) (string, []any) {
	return "DELETE FROM aiops_risk_history WHERE at < ?", []any{utcStamp(before)}
}

func (d *aiopsRiskHistoryDialect) ScanRow(rows *sql.Rows) (database.RiskPoint, error) {
	var p database.RiskPoint
	var at string
	if err := rows.Scan(&at, &p.Score); err != nil {
		return p, err
	}
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return p, fmt.Errorf("风险分历史的时间 %q: %w", at, err)
	}
	p.At = t
	return p, nil
}

var _ database.AIOpsRiskHistoryDialect = (*aiopsRiskHistoryDialect)(nil)

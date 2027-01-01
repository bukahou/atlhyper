package sqlite

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type conformanceReportDialect struct{}

func (d *Dialect) ConformanceReport() database.ConformanceReportDialect {
	return &conformanceReportDialect{}
}

func (d *conformanceReportDialect) Save(r *database.ConformanceReport) (string, []any) {
	return `INSERT INTO conformance_reports (cluster_id, checked_at, report_json) VALUES (?, ?, ?)
		ON CONFLICT(cluster_id) DO UPDATE SET checked_at = excluded.checked_at, report_json = excluded.report_json
		WHERE excluded.checked_at >= conformance_reports.checked_at`,
		[]any{r.ClusterID, portable.UTCStamp(r.CheckedAt), r.ReportJSON}
}

func (d *conformanceReportDialect) List() (string, []any) {
	return `SELECT cluster_id, checked_at, report_json FROM conformance_reports ORDER BY cluster_id`, nil
}

func (d *conformanceReportDialect) ScanRow(row interface{ Scan(...any) error }) (*database.ConformanceReport, error) {
	r := &database.ConformanceReport{}
	var at string
	if err := row.Scan(&r.ClusterID, &at, &r.ReportJSON); err != nil {
		return nil, err
	}
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return nil, fmt.Errorf("conformance_reports 的 checked_at %q: %w", at, err)
	}
	r.CheckedAt = t
	return r, nil
}

var _ database.ConformanceReportDialect = (*conformanceReportDialect)(nil)

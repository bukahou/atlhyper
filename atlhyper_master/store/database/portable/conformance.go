package portable

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type ConformanceReportDialect struct{}

func (d *ConformanceReportDialect) List() (string, []any) {
	return `SELECT cluster_id, checked_at, report_json FROM conformance_reports ORDER BY cluster_id`, nil
}

func (d *ConformanceReportDialect) ScanRow(row interface{ Scan(...any) error }) (*database.ConformanceReport, error) {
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

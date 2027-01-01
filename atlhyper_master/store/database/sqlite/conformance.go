package sqlite

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type conformanceReportDialect struct {
	portable.ConformanceReportDialect
}

func (d *Dialect) ConformanceReport() database.ConformanceReportDialect {
	return &conformanceReportDialect{}
}

func (d *conformanceReportDialect) Save(r *database.ConformanceReport) (string, []any) {
	return `INSERT INTO conformance_reports (cluster_id, checked_at, report_json) VALUES (?, ?, ?)
		ON CONFLICT(cluster_id) DO UPDATE SET checked_at = excluded.checked_at, report_json = excluded.report_json
		WHERE excluded.checked_at >= conformance_reports.checked_at`,
		[]any{r.ClusterID, portable.UTCStamp(r.CheckedAt), r.ReportJSON}
}

var _ database.ConformanceReportDialect = (*conformanceReportDialect)(nil)

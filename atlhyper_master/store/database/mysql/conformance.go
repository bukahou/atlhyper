package mysql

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

// Save 比已有的旧的不写；从左往右改，时刻放在最后：前面那一句要读到改之前的
func (d *conformanceReportDialect) Save(r *database.ConformanceReport) (string, []any) {
	return `INSERT INTO conformance_reports (cluster_id, checked_at, report_json) VALUES (?, ?, ?)
		ON DUPLICATE KEY UPDATE
			report_json = CASE WHEN VALUES(checked_at) >= checked_at THEN VALUES(report_json) ELSE report_json END,
			checked_at = GREATEST(checked_at, VALUES(checked_at))`,
		[]any{r.ClusterID, portable.UTCStamp(r.CheckedAt), r.ReportJSON}
}

var _ database.ConformanceReportDialect = (*conformanceReportDialect)(nil)

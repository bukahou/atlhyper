package sqlite

import (
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type serviceColorDialect struct{ portable.ServiceColorDialect }

func (d *Dialect) ServiceColor() database.ServiceColorDialect { return serviceColorDialect{} }

func (serviceColorDialect) Upsert(c database.ServiceColor) (string, []any) {
	return `INSERT INTO service_colors (` + portable.ServiceColorCols + `) VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(cluster_id, app, service) DO UPDATE SET color = excluded.color, last_seen = excluded.last_seen`,
		[]any{c.ClusterID, c.App, c.Service, c.Color, portable.UTCStamp(c.LastSeen)}
}

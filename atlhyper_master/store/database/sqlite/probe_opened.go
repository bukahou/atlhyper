package sqlite

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type probeOpenedDialect struct{ portable.ProbeOpenedDialect }

func (d *Dialect) ProbeOpened() database.ProbeOpenedDialect {
	return &probeOpenedDialect{portable.ProbeOpenedDialect{Table: "probe_first_opened", Column: "opened_at"}}
}

func (d *Dialect) ProbeAnswered() database.ProbeOpenedDialect {
	return &probeOpenedDialect{portable.ProbeOpenedDialect{Table: "probe_first_answered", Column: "answered_at"}}
}

// Upsert 时刻存成 UTC 的 RFC 3339，按字面比就是按时间比
func (d *probeOpenedDialect) Upsert(clusterID, host string, openedAt time.Time) (string, []any) {
	return fmt.Sprintf(`INSERT INTO %[1]s (cluster_id, host, %[2]s) VALUES (?, ?, ?)
		ON CONFLICT(cluster_id, host) DO UPDATE SET %[2]s = min(%[2]s, excluded.%[2]s)`, d.Table, d.Column),
		[]any{clusterID, host, portable.UTCStamp(openedAt)}
}

var _ database.ProbeOpenedDialect = (*probeOpenedDialect)(nil)

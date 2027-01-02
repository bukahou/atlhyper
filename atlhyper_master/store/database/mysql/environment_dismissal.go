package mysql

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type environmentDismissalDialect struct {
	portable.EnvironmentDismissalDialect
}

func (d *Dialect) EnvironmentDismissal() database.EnvironmentDismissalDialect {
	return &environmentDismissalDialect{}
}

func (d *environmentDismissalDialect) Upsert(userID int64, clusterID, item string, at time.Time) (string, []any) {
	return `INSERT INTO environment_dismissals (user_id, cluster_id, item, dismissed_at) VALUES (?, ?, ?, ?)
		ON DUPLICATE KEY UPDATE dismissed_at = VALUES(dismissed_at)`,
		[]any{userID, clusterID, item, portable.UTCStamp(at)}
}

var _ database.EnvironmentDismissalDialect = (*environmentDismissalDialect)(nil)

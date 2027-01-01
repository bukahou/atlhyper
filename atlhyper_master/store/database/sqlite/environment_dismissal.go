package sqlite

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type environmentDismissalDialect struct{}

func (d *Dialect) EnvironmentDismissal() database.EnvironmentDismissalDialect {
	return &environmentDismissalDialect{}
}

func (d *environmentDismissalDialect) SelectItems(userID int64, clusterID string) (string, []any) {
	return `SELECT item FROM environment_dismissals WHERE user_id = ? AND cluster_id = ? ORDER BY item`, []any{userID, clusterID}
}

func (d *environmentDismissalDialect) Upsert(userID int64, clusterID, item string, at time.Time) (string, []any) {
	return `INSERT INTO environment_dismissals (user_id, cluster_id, item, dismissed_at) VALUES (?, ?, ?, ?)
		ON CONFLICT(user_id, cluster_id, item) DO UPDATE SET dismissed_at = excluded.dismissed_at`,
		[]any{userID, clusterID, item, portable.UTCStamp(at)}
}

var _ database.EnvironmentDismissalDialect = (*environmentDismissalDialect)(nil)

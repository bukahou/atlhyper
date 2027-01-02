package mysql

import (
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type clusterWatchDialect struct{ portable.ClusterWatchDialect }

func (d *Dialect) ClusterWatch() database.ClusterWatchDialect { return &clusterWatchDialect{} }

func (d *clusterWatchDialect) InsertIfAbsent(clusterID string, at time.Time) (string, []any) {
	return `INSERT INTO cluster_watch_started (cluster_id, started_at) VALUES (?, ?) ON DUPLICATE KEY UPDATE cluster_id = VALUES(cluster_id)`, []any{clusterID, portable.UTCStamp(at)}
}

var _ database.ClusterWatchDialect = (*clusterWatchDialect)(nil)

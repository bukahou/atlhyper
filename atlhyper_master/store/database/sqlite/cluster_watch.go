package sqlite

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/portable"
)

type clusterWatchDialect struct{}

func (d *Dialect) ClusterWatch() database.ClusterWatchDialect { return &clusterWatchDialect{} }

func (d *clusterWatchDialect) SelectStartedAt(clusterID string) (string, []any) {
	return `SELECT started_at FROM cluster_watch_started WHERE cluster_id = ?`, []any{clusterID}
}

func (d *clusterWatchDialect) InsertIfAbsent(clusterID string, at time.Time) (string, []any) {
	return `INSERT INTO cluster_watch_started (cluster_id, started_at) VALUES (?, ?) ON CONFLICT(cluster_id) DO NOTHING`, []any{clusterID, portable.UTCStamp(at)}
}

func (d *clusterWatchDialect) ParseStartedAt(stored string) (time.Time, error) {
	at, err := time.Parse(time.RFC3339, stored)
	if err != nil {
		return time.Time{}, fmt.Errorf("cluster_watch_started 的 started_at %q: %w", stored, err)
	}
	return at, nil
}

var _ database.ClusterWatchDialect = (*clusterWatchDialect)(nil)

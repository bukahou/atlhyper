package portable

import (
	"fmt"
	"time"
)

type ClusterWatchDialect struct{}

func (d *ClusterWatchDialect) SelectStartedAt(clusterID string) (string, []any) {
	return `SELECT started_at FROM cluster_watch_started WHERE cluster_id = ?`, []any{clusterID}
}

func (d *ClusterWatchDialect) ParseStartedAt(stored string) (time.Time, error) {
	at, err := time.Parse(time.RFC3339, stored)
	if err != nil {
		return time.Time{}, fmt.Errorf("cluster_watch_started 的 started_at %q: %w", stored, err)
	}
	return at, nil
}

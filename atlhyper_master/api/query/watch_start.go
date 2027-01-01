package query

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// watchStartReader 从什么时候开始看一个集群，没记过为零值（database.ClusterWatchRepository 满足）
type watchStartReader interface {
	StartedAt(ctx context.Context, clusterID string) (time.Time, error)
}

// watchedWithin 从什么时候开始看这个集群，落在 from 之后才给（见 model.WatchedWithin）；没接上时为 nil
func watchedWithin(ctx context.Context, watch watchStartReader, clusterID string, from time.Time) (*string, error) {
	if watch == nil {
		return nil, nil
	}
	started, err := watch.StartedAt(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读从什么时候开始看这个集群: %w", err)
	}
	return model.WatchedWithin(started, from), nil
}

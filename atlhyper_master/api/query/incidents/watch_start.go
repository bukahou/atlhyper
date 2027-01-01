package incidents

import (
	"context"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
)

// WatchStartReader 从什么时候开始看一个集群，没记过为零值（database.ClusterWatchRepository 满足）
type WatchStartReader interface {
	StartedAt(ctx context.Context, clusterID string) (time.Time, error)
}

// WatchedWithin 从什么时候开始看这个集群，落在 from 之后才给（见 model.WatchedWithin）；没接上时为 nil
func WatchedWithin(ctx context.Context, watch WatchStartReader, clusterID string, from time.Time) (*string, error) {
	if watch == nil {
		return nil, nil
	}
	started, err := watch.StartedAt(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("读从什么时候开始看这个集群: %w", err)
	}
	return model.WatchedWithin(started, from), nil
}

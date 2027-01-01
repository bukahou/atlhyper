package k8s

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/api/service"
	"AtlHyper/atlhyper_master/changes/changes"
	"AtlHyper/common/logger"
)

var log = logger.Module("K8sHandler")

// latestRollouts 变更记录里每个工作负载最近一次发布的时间；读不到时留日志、返回 nil，
// 列表照常返回（上次更新退回到各自的创建时间）
func latestRollouts(ctx context.Context, svc service.QueryChanges, clusterID string) map[string]time.Time {
	latest, err := svc.LatestChangeAt(ctx, clusterID, changes.KindRollout)
	if err != nil {
		log.Warn("读不到最近一次发布的时间，上次更新退回到创建时间", "cluster", clusterID, "err", err)
		return nil
	}
	return latest
}

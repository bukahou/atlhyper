// atlhyper_master_v2/aiops/incident/recovery.go
// 事件进入恢复观察时记下的服务恢复时刻：落库（经写入队列）与读出
package incident

import (
	"context"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// ApplyRecovery 记下（覆盖）服务恢复时刻（经写入队列，排在这次进入恢复观察的状态变化之后；失败会重试）
func (s *Store) ApplyRecovery(ctx context.Context, incidentID string, at time.Time, basis string) {
	rec := &database.AIOpsIncidentRecovery{IncidentID: incidentID, At: at, Basis: basis}
	s.submit(ctx, pendingWrite{"记下事件 " + incidentID + " 的服务恢复时刻", func(ctx context.Context) error {
		return s.repo.SetRecovery(ctx, rec)
	}})
}

// ClearRecovery 删掉记下的服务恢复时刻（复发：新的一段另记）
func (s *Store) ClearRecovery(ctx context.Context, incidentID string) {
	s.submit(ctx, pendingWrite{"删掉事件 " + incidentID + " 记下的服务恢复时刻", func(ctx context.Context) error {
		return s.repo.DeleteRecovery(ctx, incidentID)
	}})
}

// RecordedRecovery 记下的服务恢复时刻；没记下或读不到时为 nil（读不到只留日志，页面按快照取）
func (s *Store) RecordedRecovery(ctx context.Context, incidentID string) *aiops.RecordedRecovery {
	rec, found, err := s.repo.GetRecovery(ctx, incidentID)
	if err != nil {
		log.Warn("读记下的服务恢复时刻失败", "id", incidentID, "err", err)
		return nil
	}
	if !found {
		return nil
	}
	return &aiops.RecordedRecovery{At: rec.At, Basis: rec.Basis}
}

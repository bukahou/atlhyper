package operations

import (
	"context"

	"AtlHyper/atlhyper_master/detect/maintenance"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/common/logger"
)

// CreateMaintenanceWindow 新建一条维护时段，返回它的 id。
// 输入不合规（含一次性的已经结束）→ model.ErrInvalidMaintenanceWindow；条数到上限 → database.ErrMaintenanceWindowLimitReached
func (s *NotifyService) CreateMaintenanceWindow(ctx context.Context, req *model.MaintenanceWindowRequest, createdBy string) (int64, error) {
	window, err := maintenance.ParseRequest(req)
	if err != nil {
		return 0, err
	}
	if window.EndsAt != nil && !window.EndsAt.After(s.now()) {
		return 0, model.NewInputProblem(model.ErrInvalidMaintenanceWindow, "endsAt", model.ProblemInThePast, nil, "结束时间须晚于现在")
	}
	window.CreatedBy = createdBy
	if err := s.repos.Windows.Create(ctx, window, maintenance.MaxWindows); err != nil {
		return 0, err
	}
	notifyLog.Info("维护时段已创建", "id", window.ID, "kind", window.Kind, "cluster", window.ClusterID, logger.KeyActor, createdBy)
	return window.ID, nil
}

// UpdateMaintenanceWindow 整体替换（改、停用）。只影响之后：已经按计划内记下的事件用它自己存的截止时刻。
// 不存在 → database.ErrMaintenanceWindowNotFound
func (s *NotifyService) UpdateMaintenanceWindow(ctx context.Context, id int64, req *model.MaintenanceWindowRequest) error {
	window, err := maintenance.ParseRequest(req)
	if err != nil {
		return err
	}
	window.ID = id
	if err := s.repos.Windows.Update(ctx, window); err != nil {
		return err
	}
	notifyLog.Info("维护时段已修改", "id", id, "kind", window.Kind, "enabled", window.Enabled)
	return nil
}

// DeleteMaintenanceWindow 删除一条；同样只影响之后。不存在 → database.ErrMaintenanceWindowNotFound
func (s *NotifyService) DeleteMaintenanceWindow(ctx context.Context, id int64) error {
	if err := s.repos.Windows.Delete(ctx, id); err != nil {
		return err
	}
	notifyLog.Info("维护时段已删除", "id", id)
	return nil
}

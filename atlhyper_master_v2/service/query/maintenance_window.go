package query

import (
	"context"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/atlhyper_master_v2/model/convert"
)

// MaintenanceWindowReader 维护时段（只读）
type MaintenanceWindowReader interface {
	GetByID(ctx context.Context, id int64) (*database.MaintenanceWindow, error)
	List(ctx context.Context) ([]*database.MaintenanceWindow, error)
}

// ListMaintenanceWindows 全部维护时段（先建的在前），带现在的状态与这一次或下一次的起止
func (q *NotifyQuery) ListMaintenanceWindows(ctx context.Context) ([]model.MaintenanceWindow, error) {
	windows, err := q.notify.Windows.List(ctx)
	if err != nil {
		return nil, err
	}
	return convert.MaintenanceWindowItems(windows, q.currentTime())
}

// GetMaintenanceWindow 一条维护时段；不存在时返回 (nil, nil)
func (q *NotifyQuery) GetMaintenanceWindow(ctx context.Context, id int64) (*model.MaintenanceWindow, error) {
	window, err := q.notify.Windows.GetByID(ctx, id)
	if err != nil || window == nil {
		return nil, err
	}
	item, err := convert.MaintenanceWindowItem(window, q.currentTime())
	if err != nil {
		return nil, err
	}
	return &item, nil
}

package query

import (
	"cmp"
	"context"
	"slices"

	"AtlHyper/atlhyper_master/detect/maintenance"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master_v2/model/convert"
)

// MaintenanceWindowReader 维护时段（只读）
type MaintenanceWindowReader interface {
	GetByID(ctx context.Context, id int64) (*database.MaintenanceWindow, error)
	List(ctx context.Context) ([]*database.MaintenanceWindow, error)
}

// maintenanceStateOrder 列表里各种状态的先后：先看现在在不在时段里，再看下一次；停用的、已经结束的在后
var maintenanceStateOrder = []string{maintenance.StateActive, maintenance.StateUpcoming, maintenance.StateDisabled, maintenance.StateEnded}

// ListMaintenanceWindows 全部维护时段，带现在的状态与这一次或下一次的起止。先后：正在进行的（先结束的在前）、
// 还没到的（下一次近的在前）、停用的、已经结束的（最近结束的在前）；其余按编号
func (q *NotifyQuery) ListMaintenanceWindows(ctx context.Context) ([]model.MaintenanceWindow, error) {
	windows, err := q.notify.Windows.List(ctx)
	if err != nil {
		return nil, err
	}
	items, err := convert.MaintenanceWindowItems(windows, q.currentTime())
	if err != nil {
		return nil, err
	}
	slices.SortStableFunc(items, compareMaintenanceWindows)
	return items, nil
}

// compareMaintenanceWindows 见 ListMaintenanceWindows；时刻都是同一种写法的 UTC 文本，按文本比就是按先后比
func compareMaintenanceWindows(a, b model.MaintenanceWindow) int {
	if a.State != b.State {
		return cmp.Compare(slices.Index(maintenanceStateOrder, a.State), slices.Index(maintenanceStateOrder, b.State))
	}
	order := 0
	switch a.State {
	case maintenance.StateActive:
		order = cmp.Compare(a.Occurrence.EndsAt, b.Occurrence.EndsAt)
	case maintenance.StateUpcoming:
		order = cmp.Compare(a.Occurrence.StartsAt, b.Occurrence.StartsAt)
	case maintenance.StateEnded: // 只有一次性的会结束
		order = cmp.Compare(*b.EndsAt, *a.EndsAt)
	}
	return cmp.Or(order, cmp.Compare(a.ID, b.ID))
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

package convert

import (
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/detect/maintenance"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/store/database"
)

// MaintenanceWindowItem 一条维护时段；状态与这一次（下一次）的起止由给定时刻算出，算不出来时返回错误
func MaintenanceWindowItem(src *database.MaintenanceWindow, now time.Time) (model.MaintenanceWindow, error) {
	state, occurrence, err := maintenance.Status(src, now)
	if err != nil {
		return model.MaintenanceWindow{}, err
	}
	out := model.MaintenanceWindow{
		ID: src.ID, Name: src.Name, ClusterID: src.ClusterID, Namespace: src.Namespace, Subject: src.Subject, Kind: src.Kind,
		Weekdays: make([]int, 0, len(src.Weekdays)), Enabled: src.Enabled, State: state,
		CreatedBy: src.CreatedBy, CreatedAt: formatUTC(src.CreatedAt), UpdatedAt: formatUTC(src.UpdatedAt),
	}
	if occurrence != nil {
		out.Occurrence = &model.MaintenanceOccurrence{StartsAt: formatUTC(occurrence.StartsAt), EndsAt: formatUTC(occurrence.EndsAt)}
	}
	if src.Kind == database.MaintenanceOnce {
		start, end := formatUTC(*src.StartsAt), formatUTC(*src.EndsAt)
		out.StartsAt, out.EndsAt = &start, &end
		return out, nil
	}
	for _, day := range src.Weekdays {
		out.Weekdays = append(out.Weekdays, int(day))
	}
	startTime, minutes, zone := src.StartTime, src.DurationMinutes, src.TimeZone
	out.StartTime, out.DurationMinutes, out.TimeZone = &startTime, &minutes, &zone
	return out, nil
}

// MaintenanceWindowItems 批量转换；有一条算不出来就返回错误（⛔ 不悄悄少列一条）
func MaintenanceWindowItems(src []*database.MaintenanceWindow, now time.Time) ([]model.MaintenanceWindow, error) {
	result := make([]model.MaintenanceWindow, 0, len(src))
	for _, w := range src {
		item, err := MaintenanceWindowItem(w, now)
		if err != nil {
			return nil, fmt.Errorf("维护时段 %d: %w", w.ID, err)
		}
		result = append(result, item)
	}
	return result, nil
}

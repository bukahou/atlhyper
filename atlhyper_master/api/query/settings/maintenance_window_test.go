package settings

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

type fixedWindows struct{ list []*database.MaintenanceWindow }

func (f fixedWindows) List(context.Context) ([]*database.MaintenanceWindow, error) {
	return f.list, nil
}
func (f fixedWindows) GetByID(context.Context, int64) (*database.MaintenanceWindow, error) {
	return nil, nil
}

// 列表的先后：正在进行的（先结束的在前）、还没到的（下一次近的在前）、停用的、已结束的（最近结束的在前）；同样的按编号
func TestListMaintenanceWindows_Order(t *testing.T) {
	now := time.Date(2026, 1, 4, 22, 5, 0, 0, time.UTC)
	once := func(id int64, start, end time.Duration, enabled bool) *database.MaintenanceWindow {
		s, e := now.Add(start), now.Add(end)
		return &database.MaintenanceWindow{ID: id, Kind: database.MaintenanceOnce, StartsAt: &s, EndsAt: &e, Enabled: enabled}
	}
	q := NewNotifyQuery(NotifyRepos{Windows: fixedWindows{[]*database.MaintenanceWindow{
		once(1, -9*time.Hour, -8*time.Hour, true),
		once(2, -3*time.Hour, -2*time.Hour, true),
		once(3, time.Hour, 2*time.Hour, false),
		once(4, 5*time.Hour, 6*time.Hour, true),
		{ID: 5, Kind: database.MaintenanceWeekly, Weekdays: []time.Weekday{time.Monday}, StartTime: "07:30", DurationMinutes: 20, TimeZone: "Asia/Tokyo", Enabled: true},
		once(6, -time.Hour, 2*time.Hour, true),
		once(7, -time.Hour, time.Hour, true),
		once(8, 5*time.Hour, 6*time.Hour, true),
	}}}, func() time.Time { return now })
	list, err := q.ListMaintenanceWindows(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	want := []int64{7, 6, 5, 4, 8, 3, 2, 1}
	for i, w := range list {
		if len(list) != len(want) || w.ID != want[i] {
			t.Fatalf("第 %d 条是 %d，要按 %v 排：%+v", i+1, w.ID, want, list)
		}
	}
}

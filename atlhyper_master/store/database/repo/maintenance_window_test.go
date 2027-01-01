package repo_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

func TestMaintenanceWindow_CRUD(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	start, end := notifyT0, notifyT0.Add(2*time.Hour)
	weekly := &database.MaintenanceWindow{Name: "每周重启", ClusterID: "c1", Namespace: "shop", Subject: "shop/ingress/web", Kind: database.MaintenanceWeekly,
		Weekdays: []time.Weekday{time.Monday, time.Sunday}, StartTime: "07:00", DurationMinutes: 20, TimeZone: "Asia/Tokyo", Enabled: true, CreatedBy: "alice"}
	once := &database.MaintenanceWindow{Name: "换硬盘", Kind: database.MaintenanceOnce, StartsAt: &start, EndsAt: &end, CreatedBy: "bob"}
	for _, w := range []*database.MaintenanceWindow{weekly, once} {
		if err := db.MaintenanceWindows.Create(ctx, w, 2); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.MaintenanceWindows.Create(ctx, &database.MaintenanceWindow{Name: "多一条", Kind: database.MaintenanceOnce, StartsAt: &start, EndsAt: &end}, 2); !errors.Is(err, database.ErrMaintenanceWindowLimitReached) {
		t.Errorf("到上限不再写，得到 %v", err)
	}

	list, err := db.MaintenanceWindows.List(ctx)
	if err != nil || len(list) != 2 || list[0].ID != weekly.ID || list[1].ID != once.ID {
		t.Fatalf("先建的在前，得到 %+v, %v", list, err)
	}
	got := list[0]
	if got.Name != "每周重启" || got.ClusterID != "c1" || got.Namespace != "shop" || got.Subject != "shop/ingress/web" || got.Kind != "weekly" ||
		!slices.Equal(got.Weekdays, []time.Weekday{1, 0}) || got.StartTime != "07:00" || got.DurationMinutes != 20 || got.TimeZone != "Asia/Tokyo" ||
		!got.Enabled || got.CreatedBy != "alice" || got.StartsAt != nil || got.EndsAt != nil || got.CreatedAt.IsZero() || got.UpdatedAt.IsZero() {
		t.Errorf("取回的不对：%+v", got)
	}
	if o := list[1]; o.StartsAt == nil || !o.StartsAt.Equal(start) || !o.EndsAt.Equal(end) || o.Enabled || len(o.Weekdays) != 0 {
		t.Errorf("一次性的取回不对：%+v", o)
	}

	got.Name, got.Enabled, got.CreatedBy = "改过名", false, "mallory"
	if err := db.MaintenanceWindows.Update(ctx, got); err != nil {
		t.Fatal(err)
	}
	after, err := db.MaintenanceWindows.GetByID(ctx, weekly.ID)
	if err != nil || after.Name != "改过名" || after.Enabled || after.CreatedBy != "alice" || !after.CreatedAt.Equal(got.CreatedAt) {
		t.Errorf("改名、停用，创建人与创建时刻不变：%+v, %v", after, err)
	}

	if err := db.MaintenanceWindows.Delete(ctx, weekly.ID); err != nil {
		t.Fatal(err)
	}
	if gone, err := db.MaintenanceWindows.GetByID(ctx, weekly.ID); gone != nil || err != nil {
		t.Errorf("删掉的取不到：%+v, %v", gone, err)
	}
	for name, err := range map[string]error{"删": db.MaintenanceWindows.Delete(ctx, weekly.ID), "改": db.MaintenanceWindows.Update(ctx, got)} {
		if !errors.Is(err, database.ErrMaintenanceWindowNotFound) {
			t.Errorf("%s不存在的：%v", name, err)
		}
	}
	// 编号不复用：事件记着自己当初按哪一条算的
	again := &database.MaintenanceWindow{Name: "新的", Kind: database.MaintenanceOnce, StartsAt: &start, EndsAt: &end}
	if err := db.MaintenanceWindows.Delete(ctx, once.ID); err != nil {
		t.Fatal(err)
	}
	if err := db.MaintenanceWindows.Create(ctx, again, 2); err != nil || again.ID <= once.ID {
		t.Errorf("删掉的编号不再用：%d（原来 %d）, %v", again.ID, once.ID, err)
	}
}

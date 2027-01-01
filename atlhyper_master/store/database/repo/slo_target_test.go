package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 改目标：已有的那条要把窗口一起改掉，创建与更新时间是真实时刻（不是零值）
func TestSLOTarget_UpsertUpdatesWindowAndStamps(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	t0 := time.Date(2026, 12, 2, 1, 0, 0, 0, time.UTC)
	first := &database.SLOTarget{ClusterID: "c1", Host: "shop.example.com", WindowDays: 7, AvailabilityTarget: 99, P95LatencyTarget: 300, CreatedAt: t0, UpdatedAt: t0}
	if err := db.SLO.UpsertTarget(ctx, first); err != nil {
		t.Fatal(err)
	}
	t1 := t0.Add(time.Hour)
	second := &database.SLOTarget{ClusterID: "c1", Host: "shop.example.com", WindowDays: 3, AvailabilityTarget: 99.5, P95LatencyTarget: 400, CreatedAt: t1, UpdatedAt: t1}
	if err := db.SLO.UpsertTarget(ctx, second); err != nil {
		t.Fatal(err)
	}
	got, err := db.SLO.GetTargets(ctx, "c1")
	if err != nil || len(got) != 1 {
		t.Fatalf("%v %v", got, err)
	}
	g := got[0]
	if g.WindowDays != 3 || g.P95LatencyTarget != 400 || g.AvailabilityTarget != 99.5 {
		t.Errorf("改过的取值：%+v", g)
	}
	if !g.CreatedAt.Equal(t0) || !g.UpdatedAt.Equal(t1) {
		t.Errorf("创建时间留第一次的、更新时间取这一次的：%v %v", g.CreatedAt, g.UpdatedAt)
	}
}

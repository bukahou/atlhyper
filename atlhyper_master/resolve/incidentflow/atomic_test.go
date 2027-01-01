package incidentflow

import (
	"context"
	"testing"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
)

// breakTimeline 让时间线写不进去（库里的触发器拒绝插入），处理人表照常可写
func breakTimeline(t *testing.T, db *database.DB) func() {
	t.Helper()
	ctx := context.Background()
	if _, err := db.Conn.ExecContext(ctx, `CREATE TRIGGER fail_timeline BEFORE INSERT ON aiops_incident_timeline BEGIN SELECT RAISE(ABORT, 'timeline unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	return func() {
		if _, err := db.Conn.ExecContext(ctx, `DROP TRIGGER fail_timeline`); err != nil {
			t.Fatal(err)
		}
	}
}

func ownerOf(t *testing.T, db *database.DB, incidentID string) *database.IncidentOwner {
	t.Helper()
	o, err := db.IncidentOwners.Get(context.Background(), incidentID)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

// seenNow 页面上此刻看到的处理人版本
func seenNow(t *testing.T, db *database.DB, incidentID string) int64 {
	t.Helper()
	v, err := db.IncidentOwners.Ownerships(context.Background(), []string{incidentID})
	if err != nil {
		t.Fatal(err)
	}
	return v[incidentID].Version
}

func timelineCount(t *testing.T, db *database.DB, incidentID string) int {
	t.Helper()
	items, err := db.AIOpsIncident.GetTimeline(context.Background(), incidentID)
	if err != nil {
		t.Fatal(err)
	}
	return len(items)
}

// 认领、转交、放手：时间线写不进去时返回失败，处理人也不变、不发活动（改处理人与写时间线同一个事务）
func TestFlow_OwnerChangeAndTimelineAreAtomic(t *testing.T) {
	s, db := setup(t)
	ctx := context.Background()
	alice, bob := userID(t, db, "alice"), userID(t, db, "bob")
	var published []aiops.IncidentActivity
	s.SubscribeActivity(func(a aiops.IncidentActivity) { published = append(published, a) })
	before := timelineCount(t, db, "inc-live")

	// 认领：没人认领的事件，时间线写不进去 → 失败、仍没人认领
	restore := breakTimeline(t, db)
	if _, err := s.Claim(ctx, "inc-live", alice, seenNow(t, db, "inc-live")); err == nil {
		t.Fatal("时间线写不进去时认领应失败")
	}
	if o := ownerOf(t, db, "inc-live"); o != nil {
		t.Errorf("认领失败后处理人不应改变：%+v", o)
	}
	restore()

	// 正常认领（对照）
	if _, err := s.Claim(ctx, "inc-live", alice, seenNow(t, db, "inc-live")); err != nil {
		t.Fatal(err)
	}

	// 转交：失败后处理人仍是 alice
	restore = breakTimeline(t, db)
	if _, err := s.Handoff(ctx, "inc-live", alice, bob, "交给你", seenNow(t, db, "inc-live")); err == nil {
		t.Fatal("时间线写不进去时转交应失败")
	}
	if o := ownerOf(t, db, "inc-live"); o == nil || o.UserID != alice {
		t.Errorf("转交失败后处理人应仍是 alice：%+v", o)
	}
	// 放手：失败后处理人仍是 alice
	if err := s.Release(ctx, "inc-live", alice, seenNow(t, db, "inc-live")); err == nil {
		t.Fatal("时间线写不进去时放手应失败")
	}
	if o := ownerOf(t, db, "inc-live"); o == nil || o.UserID != alice {
		t.Errorf("放手失败后处理人应仍是 alice：%+v", o)
	}
	restore()

	if len(published) != 1 || published[0].Kind != aiops.ActivityClaimed {
		t.Errorf("只有成功的那一次认领发活动：%+v", published)
	}
	if got := timelineCount(t, db, "inc-live"); got != before+1 {
		t.Errorf("时间线只多成功的那一条：%d → %d", before, got)
	}

	// 对照：正常转交、放手照旧
	if _, err := s.Handoff(ctx, "inc-live", alice, bob, "交给你", seenNow(t, db, "inc-live")); err != nil {
		t.Fatal(err)
	}
	if o := ownerOf(t, db, "inc-live"); o == nil || o.UserID != bob {
		t.Errorf("转交后是 bob：%+v", o)
	}
	if err := s.Release(ctx, "inc-live", bob, seenNow(t, db, "inc-live")); err != nil {
		t.Fatal(err)
	}
	if o := ownerOf(t, db, "inc-live"); o != nil {
		t.Errorf("放手后没人：%+v", o)
	}
	if got := timelineCount(t, db, "inc-live"); got != before+3 {
		t.Errorf("时间线：%d → %d", before, got)
	}
}

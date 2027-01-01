package repo_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// putOwnerWithoutVersion 直接写一行处理人，不带版本（改版前就有的行）
func putOwnerWithoutVersion(t *testing.T, db *database.DB, o *database.IncidentOwner) {
	t.Helper()
	if _, err := db.Conn.Exec(`INSERT INTO incident_owners (incident_id, user_id, name, claimed_at) VALUES (?, ?, ?, ?)`, o.IncidentID, o.UserID, o.Name, database.Stamp(o.ClaimedAt)); err != nil {
		t.Fatal(err)
	}
}

func TestIncidentOwners(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	if o, err := db.IncidentOwners.Get(ctx, "inc-1"); o != nil || err != nil {
		t.Fatalf("没人认领：%+v %v", o, err)
	}
	if err := db.AIOpsIncident.CreateIncident(ctx, &database.AIOpsIncident{ID: "inc-1", ClusterID: "c1", State: "warning", Severity: "high", Subject: "shop/deployment/checkout", StartedAt: at, CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	change := func(expected int64, o *database.IncidentOwner) {
		t.Helper()
		entry := &database.AIOpsIncidentTimeline{IncidentID: "inc-1", Timestamp: at, EventType: "claimed", Detail: "{}"}
		if err := db.IncidentOwners.Change(ctx, database.OwnerChange{IncidentID: "inc-1", Expected: expected, Owner: o, Timeline: entry}); err != nil {
			t.Fatal(err)
		}
	}
	change(0, &database.IncidentOwner{IncidentID: "inc-1", UserID: 3, Name: "alice", ClaimedAt: at})
	change(1, &database.IncidentOwner{IncidentID: "inc-1", UserID: 4, Name: "bob", ClaimedAt: at.Add(time.Minute)})
	o, err := db.IncidentOwners.Get(ctx, "inc-1")
	if err != nil || o.UserID != 4 || o.Name != "bob" || !o.ClaimedAt.Equal(at.Add(time.Minute)) {
		t.Errorf("转交后覆盖：%+v %v", o, err)
	}
	many, err := db.IncidentOwners.Ownerships(ctx, []string{"inc-1", "inc-2"})
	if err != nil || many["inc-1"].Owner == nil || many["inc-1"].Owner.Name != "bob" || !many["inc-1"].Owner.ClaimedAt.Equal(at.Add(time.Minute)) || many["inc-2"].Owner != nil {
		t.Errorf("一批：%+v %v", many, err)
	}
	change(2, nil)
	if o, _ := db.IncidentOwners.Get(ctx, "inc-1"); o != nil {
		t.Error("放手后没有处理人")
	}
}

// 有条件的处理人变更：事件仍在进行、版本对得上才改，版本前进一次（放手也前进）；不成时整笔不写，按原因给错误
func TestIncidentOwners_Change(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	for _, inc := range []*database.AIOpsIncident{
		{ID: "inc-live", ClusterID: "c1", State: "warning", Severity: "high", Subject: "shop/deployment/checkout", StartedAt: at, CreatedAt: at},
		{ID: "inc-done", ClusterID: "c1", State: "recovery", Severity: "low", Subject: "shop/deployment/web", StartedAt: at, CreatedAt: at},
	} {
		if err := db.AIOpsIncident.CreateIncident(ctx, inc); err != nil {
			t.Fatal(err)
		}
	}
	entry := func(id string) *database.AIOpsIncidentTimeline {
		return &database.AIOpsIncidentTimeline{IncidentID: id, Timestamp: at, EventType: "claimed", Detail: "{}"}
	}
	owner := func(id string, user int64) *database.IncidentOwner {
		return &database.IncidentOwner{IncidentID: id, UserID: user, Name: "u", ClaimedAt: at}
	}
	timeline := func(id string) int {
		items, err := db.AIOpsIncident.GetTimeline(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return len(items)
	}
	version := func(id string) int64 {
		v, err := db.IncidentOwners.Ownerships(ctx, []string{id})
		if err != nil {
			t.Fatal(err)
		}
		return v[id].Version
	}

	// 改版前的处理人行（没有版本）：读出来版本 0，带 0 照常改
	putOwnerWithoutVersion(t, db, owner("inc-live", 3))
	if v := version("inc-live"); v != 0 {
		t.Fatalf("没有版本的事件按 0：%d", v)
	}
	for name, c := range map[string]struct {
		change database.OwnerChange
		want   error
	}{
		"版本对不上":  {database.OwnerChange{IncidentID: "inc-live", Expected: 1, Owner: owner("inc-live", 4), Timeline: entry("inc-live")}, database.ErrOwnerVersionChanged},
		"已不在进行中": {database.OwnerChange{IncidentID: "inc-done", Expected: 0, Owner: owner("inc-done", 4), Timeline: entry("inc-done")}, database.ErrOwnerIncidentInactive},
		"没有这起事件": {database.OwnerChange{IncidentID: "nope", Expected: 0, Owner: owner("nope", 4), Timeline: entry("nope")}, database.ErrOwnerIncidentMissing},
		"放手时没人":  {database.OwnerChange{IncidentID: "inc-done", Expected: 0, Timeline: entry("inc-done")}, database.ErrOwnerIncidentInactive},
	} {
		if err := db.IncidentOwners.Change(ctx, c.change); !errors.Is(err, c.want) {
			t.Errorf("%s：应为 %v：%v", name, c.want, err)
		}
	}
	if o, _ := db.IncidentOwners.Get(ctx, "inc-live"); o == nil || o.UserID != 3 {
		t.Errorf("没改成时处理人照旧：%+v", o)
	}
	if o, _ := db.IncidentOwners.Get(ctx, "inc-done"); o != nil {
		t.Errorf("已不在进行中的不写处理人：%+v", o)
	}
	if timeline("inc-live")+timeline("inc-done") != 0 || version("inc-live") != 0 || version("inc-done") != 0 {
		t.Error("没改成时不记时间线、版本不动")
	}

	// 对照：带 0 改成 4（版本 1），再带 1 放手（版本 2）
	if err := db.IncidentOwners.Change(ctx, database.OwnerChange{IncidentID: "inc-live", Expected: 0, Owner: owner("inc-live", 4), Timeline: entry("inc-live")}); err != nil {
		t.Fatal(err)
	}
	if o, _ := db.IncidentOwners.Get(ctx, "inc-live"); o == nil || o.UserID != 4 || version("inc-live") != 1 || timeline("inc-live") != 1 {
		t.Errorf("改成 4、版本 1、一条时间线：%+v v%d", o, version("inc-live"))
	}
	if err := db.IncidentOwners.Change(ctx, database.OwnerChange{IncidentID: "inc-live", Expected: 1, Timeline: entry("inc-live")}); err != nil {
		t.Fatal(err)
	}
	if o, _ := db.IncidentOwners.Get(ctx, "inc-live"); o != nil || version("inc-live") != 2 {
		t.Errorf("放手后没人、版本 2：%+v v%d", o, version("inc-live"))
	}
	// 没人时再放手：版本对得上也按没人认领，整笔回滚（版本不前进）
	if err := db.IncidentOwners.Change(ctx, database.OwnerChange{IncidentID: "inc-live", Expected: 2, Timeline: entry("inc-live")}); !errors.Is(err, database.ErrOwnerAbsent) {
		t.Errorf("没人时放手：%v", err)
	}
	if version("inc-live") != 2 || timeline("inc-live") != 2 {
		t.Errorf("回滚后版本与时间线不变：v%d %d 条", version("inc-live"), timeline("inc-live"))
	}
}

// 处理人与版本是同一刻的：一边不停地换处理人（第 n 次换成编号 n 的人，版本随之为 n），一边读，读到的两样一直对得上
func TestIncidentOwners_OwnershipIsOneMoment(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	if err := db.AIOpsIncident.CreateIncident(ctx, &database.AIOpsIncident{ID: "inc-live", ClusterID: "c1", State: "warning", Severity: "high", Subject: "shop/deployment/checkout", StartedAt: at, CreatedAt: at}); err != nil {
		t.Fatal(err)
	}
	const changes = 300
	done := make(chan error, 1)
	go func() {
		for n := int64(1); n <= changes; n++ {
			if err := db.IncidentOwners.Change(ctx, database.OwnerChange{IncidentID: "inc-live", Expected: n - 1,
				Owner:    &database.IncidentOwner{IncidentID: "inc-live", UserID: n, Name: "u", ClaimedAt: at},
				Timeline: &database.AIOpsIncidentTimeline{IncidentID: "inc-live", Timestamp: at, EventType: "claimed", Detail: "{}"}}); err != nil {
				done <- err
				return
			}
		}
		done <- nil
	}()
	for {
		got, err := db.IncidentOwners.Ownerships(ctx, []string{"inc-live"})
		if err != nil {
			t.Fatal(err)
		}
		o, user := got["inc-live"], int64(0)
		if o.Owner != nil {
			user = o.Owner.UserID
		}
		if user != o.Version {
			t.Fatalf("读到的处理人是第 %d 次换的，版本却是 %d", user, o.Version)
		}
		if o.Version == changes {
			break
		}
		select {
		case err := <-done:
			if err != nil {
				t.Fatal(err)
			}
		default:
		}
	}
}

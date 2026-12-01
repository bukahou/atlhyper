package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database"
)

func TestIncidentOwners(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	at := time.Date(2026, 12, 1, 5, 0, 0, 0, time.UTC)
	if o, err := db.IncidentOwners.Get(ctx, "inc-1"); o != nil || err != nil {
		t.Fatalf("没人认领：%+v %v", o, err)
	}
	if err := db.IncidentOwners.Set(ctx, &database.IncidentOwner{IncidentID: "inc-1", UserID: 3, Name: "alice", ClaimedAt: at}); err != nil {
		t.Fatal(err)
	}
	if err := db.IncidentOwners.Set(ctx, &database.IncidentOwner{IncidentID: "inc-1", UserID: 4, Name: "bob", ClaimedAt: at.Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	o, err := db.IncidentOwners.Get(ctx, "inc-1")
	if err != nil || o.UserID != 4 || o.Name != "bob" || !o.ClaimedAt.Equal(at.Add(time.Minute)) {
		t.Errorf("转交后覆盖：%+v %v", o, err)
	}
	many, err := db.IncidentOwners.GetMany(ctx, []string{"inc-1", "inc-2"})
	if err != nil || len(many) != 1 || many["inc-1"].Name != "bob" {
		t.Errorf("一批：%+v %v", many, err)
	}
	if err := db.IncidentOwners.Delete(ctx, "inc-1"); err != nil {
		t.Fatal(err)
	}
	if o, _ := db.IncidentOwners.Get(ctx, "inc-1"); o != nil {
		t.Error("放手后没有处理人")
	}
}

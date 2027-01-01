package repo_test

import (
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 存、改、读回；不提醒的标记不被后来的记录冲掉；吊销了的机器的不给
func TestMachineItems(t *testing.T) {
	db := openTestDB(t)
	ctx, at := t.Context(), time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC)
	for _, id := range []string{"m1", "m2"} {
		if err := db.Machine.Create(ctx, &database.Machine{ID: id, ClusterID: "c1", Name: id, TokenHash: id, TokenIssuedAt: at, CreatedAt: at}, 10); err != nil {
			t.Fatal(err)
		}
	}
	ref := func(machine, kind, name, owner string) database.MachineItemRef {
		return database.MachineItemRef{MachineID: machine, Kind: kind, Name: name, Owner: owner}
	}
	backup, tidy, other, web := ref("m1", "cron", "backup", "root"), ref("m1", "timer", "tidy", ""), ref("m2", "cron", "backup", "root"), ref("m1", "container", "web", "")
	save := func(state string, refs ...database.MachineItemRef) {
		t.Helper()
		var items []*database.MachineItem
		for _, r := range refs {
			items = append(items, &database.MachineItem{MachineItemRef: r, SeenAt: at, State: state})
		}
		if err := db.MachineItem.Save(ctx, items); err != nil {
			t.Fatal(err)
		}
	}
	save(`{"n":1}`, backup, tidy, other, web)
	if err := db.MachineItem.SetQuiet(ctx, backup, true); err != nil {
		t.Fatal(err)
	}
	if err := db.MachineItem.SetQuiet(ctx, ref("m1", "cron", "backup", "app"), true); !errors.Is(err, database.ErrMachineItemNotFound) {
		t.Errorf("没有的那一样：%v", err)
	}
	save(`{"n":2}`, backup)
	if err := db.MachineItem.Delete(ctx, []database.MachineItemRef{tidy}); err != nil {
		t.Fatal(err)
	}
	if err := db.Machine.Revoke(ctx, "m2", at); err != nil {
		t.Fatal(err)
	}
	got, err := db.MachineItem.ListLive(ctx, "cron", "timer")
	if err != nil || len(got) != 1 || got[0].MachineItemRef != backup || !got[0].Quiet || got[0].State != `{"n":2}` || !got[0].SeenAt.Equal(at) {
		t.Errorf("读回 %+v %v", got, err)
	}
}

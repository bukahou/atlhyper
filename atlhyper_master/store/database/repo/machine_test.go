package repo_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

func newTestMachine(id, cluster, name string) *database.Machine {
	return &database.Machine{ID: id, ClusterID: cluster, Name: name, TokenHash: "hash-" + id, TokenIssuedAt: notifyT0, CreatedBy: "alice", CreatedAt: notifyT0}
}

func TestMachine_CRUD(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	repo := db.Machine
	backup := newTestMachine("m1", "c1", "backup-01")
	backup.SometimesOff = true
	for _, m := range []*database.Machine{backup, newTestMachine("m2", "c1", "report-vm"), newTestMachine("m3", "c2", "backup-01")} { // 别的集群里可以同名
		if err := repo.Create(ctx, m, 2); err != nil {
			t.Fatal(err)
		}
	}
	if err := repo.Create(ctx, newTestMachine("m4", "c1", "backup-01"), 9); !errors.Is(err, database.ErrMachineExists) {
		t.Errorf("同一个集群里重名：%v", err)
	}
	if err := repo.Create(ctx, newTestMachine("m5", "c1", "third"), 2); !errors.Is(err, database.ErrMachineLimitReached) {
		t.Errorf("到上限：%v", err)
	}

	seen := notifyT0.Add(time.Hour)
	for what, err := range map[string]error{
		"改会不会关机": repo.SetSometimesOff(ctx, "m1", false),
		"换令牌":    repo.SetToken(ctx, "m1", "hash-new", seen),
		"记收到过":   repo.NoteSeen(ctx, "m1", seen),
		"吊销":     repo.Revoke(ctx, "m2", seen),
	} {
		if err != nil {
			t.Errorf("%s：%v", what, err)
		}
	}
	list, err := repo.ListLive(ctx)
	if err != nil || len(list) != 2 || list[0].ID != "m1" || list[1].ID != "m3" {
		t.Fatalf("吊销的不列：%+v %v", list, err)
	}
	if m := list[0]; m.ClusterID != "c1" || m.Name != "backup-01" || m.TokenHash != "hash-new" || !m.TokenIssuedAt.Equal(seen) || m.SometimesOff ||
		m.CreatedBy != "alice" || !m.CreatedAt.Equal(notifyT0) || m.LastSeenAt == nil || !m.LastSeenAt.Equal(seen) {
		t.Errorf("取回的不对：%+v", m)
	}
	if list[1].LastSeenAt != nil {
		t.Errorf("没收到过的：%v", list[1].LastSeenAt)
	}

	// 吊销过的：改不了、再吊销不了，名字可以再用
	for what, err := range map[string]error{
		"改": repo.SetSometimesOff(ctx, "m2", true), "换令牌": repo.SetToken(ctx, "m2", "x", seen), "再吊销": repo.Revoke(ctx, "m2", seen), "没有的": repo.Revoke(ctx, "nope", seen),
	} {
		if !errors.Is(err, database.ErrMachineNotFound) {
			t.Errorf("%s：%v", what, err)
		}
	}
	if err := repo.Create(ctx, newTestMachine("m6", "c1", "report-vm"), 2); err != nil {
		t.Errorf("吊销之后再用这个名字：%v", err)
	}
}

func TestMachine_Silences(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	repo := db.Machine
	if err := repo.Create(ctx, newTestMachine("m1", "c1", "backup-01"), 9); err != nil {
		t.Fatal(err)
	}
	at := func(minutes int) time.Time { return notifyT0.Add(time.Duration(minutes) * time.Minute) }
	for i := range 60 {
		for range 2 { // 没结束的那一次再记一遍：不多一条，开始的时刻也不变
			if err := repo.BeginSilence(ctx, "m1", "m1", at(10*i)); err != nil {
				t.Fatal(err)
			}
		}
		if err := repo.BeginSilence(ctx, "m1", "m1", at(10*i+1)); err != nil {
			t.Fatal(err)
		}
		if i == 59 {
			break
		}
		if err := repo.EndSilence(ctx, "m1", at(10*i+5)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := repo.ListSilences(ctx, "m1", 100)
	if err != nil || len(got) != 50 {
		t.Fatalf("只留最近 50 次：%d %v", len(got), err)
	}
	if !got[0].StartedAt.Equal(at(590)) || got[0].EndedAt != nil || !got[1].StartedAt.Equal(at(580)) || got[1].EndedAt == nil || !got[1].EndedAt.Equal(at(585)) {
		t.Errorf("新的在前，没结束的写着没结束：%+v", got[:2])
	}
	if live, err := repo.ListLive(ctx); err != nil || live[0].SilentSince == nil || !live[0].SilentSince.Equal(at(590)) || live[0].SilentWith != "m1" {
		t.Errorf("现在没有声音的要看得出来：%+v %v", live[0], err)
	}
	if err := repo.EndSilence(ctx, "m1", at(600)); err != nil {
		t.Fatal(err)
	}
	if live, err := repo.ListLive(ctx); err != nil || len(live) != 1 || live[0].SilentSince != nil || live[0].SilentWith != "" {
		t.Errorf("又有声音了：%+v %v", live, err)
	}
	if few, _ := repo.ListSilences(ctx, "m1", 3); len(few) != 3 {
		t.Errorf("只要 3 次：%d", len(few))
	}
	if none, err := repo.ListSilences(ctx, "m2", 3); err != nil || none == nil || len(none) != 0 {
		t.Errorf("没有记录的给空的：%v %v", none, err)
	}
}

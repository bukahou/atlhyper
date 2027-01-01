package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// 存取一次剖析；列表按服务筛、新的在前、不带树；清理只删更早的
func TestProfile_CreateGetListDelete(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	base := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	for i, id := range []string{"prof-a", "prof-b"} {
		if err := db.Profile.Create(ctx, &database.Profile{ID: id, ClusterID: "c1", Namespace: "shop", Service: "checkout", Pod: "checkout-1",
			Kind: "goroutine", RequestedBy: "alice", CapturedAt: base.Add(time.Duration(i) * time.Hour), TreeGz: []byte{1, 2, 3}, TopJSON: "[]", SizeBytes: 3}); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Profile.Create(ctx, &database.Profile{ID: "prof-other", ClusterID: "c1", Namespace: "shop", Service: "cart", Kind: "heap", CapturedAt: base, TreeGz: []byte{9}, TopJSON: "[]"}); err != nil {
		t.Fatal(err)
	}

	p, err := db.Profile.Get(ctx, "prof-a")
	if err != nil || p == nil || string(p.TreeGz) != "\x01\x02\x03" || !p.CapturedAt.Equal(base) || p.RequestedBy != "alice" {
		t.Fatalf("读回：%+v %v", p, err)
	}
	if missing, err := db.Profile.Get(ctx, "nope"); missing != nil || err != nil {
		t.Errorf("没有时 (nil, nil)：%v %v", missing, err)
	}
	list, err := db.Profile.ListByService(ctx, "c1", "shop", "checkout", nil, 10)
	if err != nil || len(list) != 2 || list[0].ID != "prof-b" || len(list[0].TreeGz) != 0 {
		t.Fatalf("列表：%+v %v", list, err)
	}
	if n, err := db.Profile.DeleteBefore(ctx, base.Add(30*time.Minute)); err != nil || n != 2 {
		t.Fatalf("清理：%d %v", n, err)
	}
}

// 剖析带环境：按环境列时只列这个环境的，加上不知道环境的（加环境之前抓的）；不分环境时全列
func TestProfile_ListByServiceEnv(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	base := time.Date(2026, 12, 1, 3, 0, 0, 0, time.UTC)
	dev, prod := "dev", "prod"
	for i, p := range []struct {
		id  string
		env *string
	}{{"prof-old", nil}, {"prof-dev", &dev}, {"prof-prod", &prod}} {
		if err := db.Profile.Create(ctx, &database.Profile{ID: p.id, ClusterID: "c1", Namespace: "shop", Service: "checkout", Env: p.env, Pod: "checkout-1",
			Kind: "heap", CapturedAt: base.Add(time.Duration(i) * time.Minute), TreeGz: []byte{1}, TopJSON: "[]"}); err != nil {
			t.Fatal(err)
		}
	}
	ids := func(env *string) []string {
		list, err := db.Profile.ListByService(ctx, "c1", "shop", "checkout", env, 10)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range list {
			out = append(out, p.ID)
		}
		return out
	}
	if got := ids(nil); len(got) != 3 {
		t.Errorf("不分环境应全列：%v", got)
	}
	if got := ids(&dev); len(got) != 2 || got[0] != "prof-dev" || got[1] != "prof-old" {
		t.Errorf("dev 应列 dev 的与不知道环境的：%v", got)
	}
	p, err := db.Profile.Get(ctx, "prof-old")
	if err != nil || p == nil || p.Env != nil {
		t.Errorf("旧剖析的环境读回应为 nil：%+v %v", p, err)
	}
	if p, _ := db.Profile.Get(ctx, "prof-prod"); p == nil || p.Env == nil || *p.Env != "prod" {
		t.Errorf("带环境的读回：%+v", p)
	}
}

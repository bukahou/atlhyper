package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

func changeAt(id, cluster, kind, entity string, at time.Time) database.ChangeEvent {
	return database.ChangeEvent{ID: id, ClusterID: cluster, At: at, Kind: kind, EntityKey: entity, Detail: "{}", Source: "k8s"}
}

// 按集群、时间窗、实体、种类筛选；时间倒序；条数受 limit 约束；时间存 UTC 读回来一致
func TestChangeEvents_ListFilters(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	base := time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC)
	events := []database.ChangeEvent{
		changeAt("a", "c1", "rollout", "shop/deployment/checkout", base),
		changeAt("b", "c1", "scale", "shop/deployment/checkout", base.Add(time.Minute)),
		changeAt("c", "c1", "config_changed", "shop/configmap/app", base.Add(2*time.Minute)),
		changeAt("d", "c2", "rollout", "shop/deployment/checkout", base.Add(3*time.Minute)),
		changeAt("e", "c1", "rollout", "shop/deployment/checkout", base.Add(-time.Hour)),
	}
	if err := db.ChangeEvents.InsertBatch(ctx, events); err != nil {
		t.Fatal(err)
	}
	ids := func(q database.ChangeEventQuery) []string {
		t.Helper()
		got, err := db.ChangeEvents.List(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		out := []string{}
		for _, e := range got {
			out = append(out, e.ID)
		}
		return out
	}
	window := database.ChangeEventQuery{ClusterID: "c1", Since: base, Until: base.Add(time.Hour), Limit: 50}
	if got := ids(window); len(got) != 3 || got[0] != "c" || got[2] != "a" {
		t.Errorf("时间窗内按时间倒序：got %v", got)
	}
	withEntity := window
	withEntity.EntityKey = "shop/deployment/checkout"
	if got := ids(withEntity); len(got) != 2 {
		t.Errorf("按实体：got %v", got)
	}
	withKinds := window
	withKinds.Kinds = []string{"scale", "config_changed"}
	if got := ids(withKinds); len(got) != 2 || got[0] != "c" || got[1] != "b" {
		t.Errorf("按种类：got %v", got)
	}
	limited := window
	limited.Limit = 1
	if got := ids(limited); len(got) != 1 || got[0] != "c" {
		t.Errorf("limit：got %v", got)
	}
	if n, err := db.ChangeEvents.Count(ctx, limited); err != nil || n != 3 {
		t.Errorf("Count 不受 limit 约束：%d err %v", n, err)
	}
	all, err := db.ChangeEvents.List(ctx, database.ChangeEventQuery{ClusterID: "c1", Since: base.Add(time.Minute), Until: base.Add(90 * time.Second), Limit: 5})
	if err != nil || len(all) != 1 || !all[0].At.Equal(base.Add(time.Minute)) || all[0].At.Location() != time.UTC {
		t.Errorf("时间读回：got %+v err %v", all, err)
	}
}

// 清理只删早于截止时间的，返回删除的行数
func TestChangeEvents_DeleteBefore(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	base := time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC)
	if err := db.ChangeEvents.InsertBatch(ctx, []database.ChangeEvent{
		changeAt("old", "c1", "rollout", "shop/deployment/a", base.Add(-31*24*time.Hour)),
		changeAt("new", "c1", "rollout", "shop/deployment/a", base),
	}); err != nil {
		t.Fatal(err)
	}
	n, err := db.ChangeEvents.DeleteBefore(ctx, base.Add(-30*24*time.Hour))
	if err != nil || n != 1 {
		t.Fatalf("删除 %d 行, err %v", n, err)
	}
	left, _ := db.ChangeEvents.List(ctx, database.ChangeEventQuery{ClusterID: "c1", Since: base.Add(-60 * 24 * time.Hour), Limit: 10})
	if len(left) != 1 || left[0].ID != "new" {
		t.Errorf("剩下 %+v", left)
	}
}

// 一批里有一条写不进去（主键重复），整批都不写
func TestChangeEvents_InsertBatchIsAtomic(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	base := time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC)
	err := db.ChangeEvents.InsertBatch(ctx, []database.ChangeEvent{
		changeAt("x", "c1", "rollout", "shop/deployment/a", base),
		changeAt("x", "c1", "scale", "shop/deployment/a", base),
	})
	if err == nil {
		t.Fatal("主键重复应当报错")
	}
	left, _ := db.ChangeEvents.List(ctx, database.ChangeEventQuery{ClusterID: "c1", Since: base.Add(-time.Hour), Limit: 10})
	if len(left) != 0 {
		t.Errorf("整批应当都没写：%+v", left)
	}
}

// 每个对象最近一次某种变更
func TestChangeEvents_LatestByKind(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	base := time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC)
	if err := db.ChangeEvents.InsertBatch(ctx, []database.ChangeEvent{
		changeAt("a", "c1", "rollout", "shop/deployment/checkout", base),
		changeAt("b", "c1", "rollout", "shop/deployment/checkout", base.Add(time.Hour)),
		changeAt("c", "c1", "scale", "shop/deployment/checkout", base.Add(2*time.Hour)),
		changeAt("d", "c1", "rollout", "shop/deployment/catalog", base),
		changeAt("e", "c2", "rollout", "shop/deployment/checkout", base.Add(3*time.Hour)),
	}); err != nil {
		t.Fatal(err)
	}
	got, err := db.ChangeEvents.LatestByKind(ctx, "c1", "rollout")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || !got["shop/deployment/checkout"].Equal(base.Add(time.Hour)) || !got["shop/deployment/catalog"].Equal(base) {
		t.Errorf("%v", got)
	}
}

// 发布之后有没有变差写在那几条发布上，别的不动；没写过的为空串
func TestChangeEvents_SetReleaseCheck(t *testing.T) {
	db, ctx := openTestDB(t), context.Background()
	at := time.Date(2026, 11, 30, 5, 0, 0, 0, time.UTC)
	pending := changeAt("b", "c1", "rollout", "shop/deployment/cart", at)
	pending.ReleaseCheck = "{}"
	if err := db.ChangeEvents.InsertBatch(ctx, []database.ChangeEvent{changeAt("a", "c1", "rollout", "shop/deployment/checkout", at), pending, changeAt("c", "c1", "rollout", "shop/deployment/api", at)}); err != nil {
		t.Fatal(err)
	}
	if err := db.ChangeEvents.SetReleaseCheck(ctx, []string{"a", "c"}, `{"judged":true}`); err != nil {
		t.Fatal(err)
	}
	if err := db.ChangeEvents.SetReleaseCheck(ctx, nil, "x"); err != nil {
		t.Errorf("一条都没有时什么也不做：%v", err)
	}
	rows, err := db.ChangeEvents.List(ctx, database.ChangeEventQuery{ClusterID: "c1", Since: at, Limit: 10})
	if err != nil || len(rows) != 3 {
		t.Fatalf("%v %v", rows, err)
	}
	for i, want := range []string{`{"judged":true}`, "{}", `{"judged":true}`} {
		if rows[i].ReleaseCheck != want {
			t.Errorf("%s：%q，要 %q", rows[i].ID, rows[i].ReleaseCheck, want)
		}
	}
}

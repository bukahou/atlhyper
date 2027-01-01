package changes

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
)

func openChangeRepo(t *testing.T) database.ChangeEventRepository {
	t.Helper()
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	return db.ChangeEvents
}

// 同步带来、带提交号的发布才认：取时间窗里最近的一条；手动改的、提交号是分支名的、别的对象的、时间窗外的都不认
func TestSyncedReleaseOf(t *testing.T) {
	ctx := context.Background()
	store := openChangeRepo(t)
	base := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	ev := func(id, entity, origin, detail string, at time.Time) database.ChangeEvent {
		return database.ChangeEvent{ID: id, ClusterID: "cluster-a", At: at, Kind: KindRollout, EntityKey: entity, Detail: detail, Source: SourceK8s, Origin: origin}
	}
	if err := store.InsertBatch(ctx, []database.ChangeEvent{
		ev("r1", "shop/deployment/checkout", OriginArgoCD, `{"argoApp":"shop","argoRevision":"abc1234"}`, base.Add(-20*time.Minute)),
		ev("r2", "shop/deployment/checkout", OriginArgoCD, `{"argoApp":"shop","argoRevision":"def5678"}`, base.Add(-3*time.Minute)),
		ev("r3", "shop/deployment/gateway", OriginManual, `{}`, base.Add(-2*time.Minute)),
		ev("r4", "shop/deployment/cart", OriginArgoCD, `{"argoApp":"shop","argoRevision":"main"}`, base.Add(-2*time.Minute)),
		ev("r5", "shop/deployment/search", OriginArgoCD, `{"argoApp":"shop"}`, base.Add(-2*time.Minute)),
	}); err != nil {
		t.Fatal(err)
	}
	r := &ChangeRecorder{repo: store}
	from, to := base.Add(-10*time.Minute), base.Add(time.Minute)
	got, err := r.SyncedReleaseOf(ctx, "cluster-a", "shop/deployment/checkout", from, to)
	if err != nil || got == nil || *got != (aiops.SyncedRelease{Origin: OriginArgoCD, App: "shop", Revision: "def5678"}) {
		t.Fatalf("时间窗里同步带来的发布：%+v %v", got, err)
	}
	for _, key := range []string{"shop/deployment/gateway", "shop/deployment/cart", "shop/deployment/search", "shop/deployment/unknown"} {
		if got, err := r.SyncedReleaseOf(ctx, "cluster-a", key, from, to); err != nil || got != nil {
			t.Errorf("%s 不认：%+v %v", key, got, err)
		}
	}
	if got, _ := r.SyncedReleaseOf(ctx, "cluster-a", "shop/deployment/checkout", base.Add(-time.Minute), to); got != nil {
		t.Errorf("时间窗之前的发布不认：%+v", got)
	}
	if got, _ := r.SyncedReleaseOf(ctx, "cluster-b", "shop/deployment/checkout", from, to); got != nil {
		t.Errorf("别的集群不认：%+v", got)
	}
	// 时间窗的右端含在内（发布与异常在同一份快照里先后被看到）
	if got, _ := r.SyncedReleaseOf(ctx, "cluster-a", "shop/deployment/checkout", base.Add(-4*time.Minute), base.Add(-3*time.Minute)); got == nil {
		t.Error("正好在时间窗右端的发布要认")
	}
}

// 时间窗里最近一次发布的时刻：别的对象、别的种类、窗外的都不算；没有时 ok = false
func TestLastRolloutAt(t *testing.T) {
	ctx := context.Background()
	store := openChangeRepo(t)
	base := time.Date(2026, 3, 1, 8, 0, 0, 0, time.UTC)
	const key = "shop/statefulset/checkout"
	ev := func(id, kind, entity string, at time.Time) database.ChangeEvent {
		return database.ChangeEvent{ID: id, ClusterID: "cluster-a", At: at, Kind: kind, EntityKey: entity, Detail: `{}`, Source: SourceK8s, Origin: OriginManual}
	}
	if err := store.InsertBatch(ctx, []database.ChangeEvent{
		ev("r1", KindRollout, key, base.Add(-8*time.Minute)), ev("r2", KindRollout, key, base.Add(-3*time.Minute)), ev("r3", KindRollout, key, base.Add(5*time.Minute)),
		ev("s1", KindScale, key, base.Add(-time.Minute)), ev("o1", KindRollout, "shop/statefulset/cart", base.Add(-time.Minute)),
	}); err != nil {
		t.Fatal(err)
	}
	r := &ChangeRecorder{repo: store}
	if at, ok, err := r.LastRolloutAt(ctx, "cluster-a", key, base.Add(-10*time.Minute), base); err != nil || !ok || !at.Equal(base.Add(-3*time.Minute)) {
		t.Errorf("窗里最近的一次：%v %v %v", at, ok, err)
	}
	if at, ok, err := r.LastRolloutAt(ctx, "cluster-a", key, base.Add(-2*time.Minute), base); err != nil || ok {
		t.Errorf("窗里没有：%v %v %v", at, ok, err)
	}
}

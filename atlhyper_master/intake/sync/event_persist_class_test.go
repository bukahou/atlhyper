package sync

import (
	"context"
	"crypto/md5"
	"fmt"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/intake/datahub/memory"
	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/repo"
	"AtlHyper/atlhyper_master/store/database/sqlite"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/kube"
)

func pullFailedEvent(name string, count int32, last time.Time, message string) cluster.Event {
	e := backOffEvent(name, count, last, message)
	e.Reason = "Failed"
	e.InvolvedObject = kube.ResourceRef{Kind: "Pod", Namespace: "shop", Name: "checkout-7d9f8c6b5d-x2k4p"}
	return e
}

const (
	pullRateLimited = `Failed to pull image "registry.example.com/shop/checkout:v2": failed to copy: httpReadSeeker: failed open: unexpected status code https://registry.example.com/v2/shop/checkout/manifests/sha256:0123456789abcdef0123456789abcdef: 429 Too Many Requests`
	pullBackOff     = "Error: ImagePullBackOff"
)

// 同一对象、同一原因、消息属于不同类别的两条 K8s 事件分开留两行：拉取被限流（带 429）那一条不被后来的 ImagePullBackOff 盖掉
func TestSync_DifferentMessageClassesKeepSeparateRows(t *testing.T) {
	svc, store, repo := newSyncFixture(t)
	last := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	setEvents(t, store,
		pullFailedEvent("checkout.1", 2, last.Add(-time.Minute), pullRateLimited),
		pullFailedEvent("checkout.2", 5, last, pullBackOff),
	)
	if err := svc.Sync("c1"); err != nil {
		t.Fatal(err)
	}
	if len(repo.batches) != 1 || len(repo.batches[0]) != 2 {
		t.Fatalf("两类消息应各一行，实际 %+v", repo.batches)
	}
	byMessage := map[string]*database.ClusterEvent{}
	for _, row := range repo.batches[0] {
		byMessage[row.Message] = row
	}
	if r := byMessage[pullRateLimited]; r == nil || r.Count != 2 {
		t.Errorf("带 429 的一行应留着、次数 2，实际 %+v", r)
	}
	if r := byMessage[pullBackOff]; r == nil || r.Count != 5 {
		t.Errorf("ImagePullBackOff 一行次数 5，实际 %+v", r)
	}
	if repo.batches[0][0].DedupKey == repo.batches[0][1].DedupKey {
		t.Error("两行的去重键应不同")
	}
}

// 阳性对照：同一类消息（只差会变的部分：生成的名字后缀、进程号）仍合并成一行，次数相加
func TestSync_SameMessageClassStillMerges(t *testing.T) {
	svc, store, repo := newSyncFixture(t)
	last := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	created := func(name string, count int32, at time.Time, pod string) cluster.Event {
		e := backOffEvent(name, count, at, `Error creating: pods "`+pod+`" is forbidden: exceeded quota: shop-quota`)
		e.Reason = "FailedCreate"
		e.InvolvedObject = kube.ResourceRef{Kind: "ReplicaSet", Namespace: "shop", Name: "checkout-7d9f8c6b5d"}
		return e
	}
	setEvents(t, store,
		created("rs.1", 3, last.Add(-time.Minute), "checkout-7d9f8c6b5d-x2k4p"),
		created("rs.2", 4, last, "checkout-7d9f8c6b5d-q8w7z"),
	)
	if err := svc.Sync("c1"); err != nil {
		t.Fatal(err)
	}
	if len(repo.batches) != 1 || len(repo.batches[0]) != 1 {
		t.Fatalf("同一类消息应合并成 1 行，实际 %+v", repo.batches)
	}
	if got := repo.batches[0][0]; got.Count != 7 || got.Message != `Error creating: pods "checkout-7d9f8c6b5d-q8w7z" is forbidden: exceeded quota: shop-quota` {
		t.Errorf("次数相加、消息取最新一条，实际 count=%d message=%q", got.Count, got.Message)
	}
}

// 写进库再读出：同一消息反复出现（K8s 的累计次数涨）仍是一行、次数跟着涨；另一类消息另起一行；
// 改版前按旧去重键（不含消息类别）写下的行不动
func TestSync_PersistedRowsByMessageClass(t *testing.T) {
	db := sqlitetest.Open(t)
	repo.Init(db, sqlite.NewDialect())
	ctx := context.Background()
	last := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	legacy := &database.ClusterEvent{
		DedupKey: generateLegacyDedupKeyForTest("c1", "Pod", "shop", "checkout-7d9f8c6b5d-x2k4p", "Failed"), ClusterID: "c1",
		Namespace: "shop", Name: "checkout.0", Type: "Warning", Reason: "Failed", Message: pullBackOff,
		InvolvedKind: "Pod", InvolvedName: "checkout-7d9f8c6b5d-x2k4p", InvolvedNamespace: "shop",
		FirstTimestamp: last.Add(-2 * time.Hour), LastTimestamp: last.Add(-time.Hour), Count: 9,
	}
	if err := db.Event.UpsertBatch(ctx, []*database.ClusterEvent{legacy}); err != nil {
		t.Fatal(err)
	}

	store := memory.NewMemoryStore(time.Minute, time.Hour)
	svc := NewEventPersistService(store, db.Event, EventPersistConfig{})
	for i, count := range []int32{2, 3, 6} {
		setEvents(t, store,
			pullFailedEvent("checkout.1", count, last.Add(time.Duration(i)*time.Minute), pullRateLimited),
			pullFailedEvent("checkout.2", 1, last, pullBackOff),
		)
		if err := svc.Sync("c1"); err != nil {
			t.Fatal(err)
		}
	}

	rows, err := db.Event.ListByInvolvedResource(ctx, "c1", "Pod", "shop", "checkout-7d9f8c6b5d-x2k4p")
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]*database.ClusterEvent{}
	for _, r := range rows {
		byKey[r.DedupKey] = r
	}
	if len(rows) != 3 {
		t.Fatalf("应有 3 行（旧行 + 两类消息各一行），实际 %d：%+v", len(rows), rows)
	}
	if old := byKey[legacy.DedupKey]; old == nil || old.Count != 9 || old.Message != pullBackOff {
		t.Errorf("旧行不动，实际 %+v", old)
	}
	var limited, backoff *database.ClusterEvent
	for _, r := range rows {
		switch {
		case r.DedupKey == legacy.DedupKey:
		case r.Message == pullRateLimited:
			limited = r
		case r.Message == pullBackOff:
			backoff = r
		}
	}
	if limited == nil || limited.Count != 6 || !limited.LastTimestamp.Equal(last.Add(2*time.Minute)) {
		t.Errorf("带 429 的一行：次数随 K8s 的累计数涨到 6、最近时刻跟着走，实际 %+v", limited)
	}
	if backoff == nil || backoff.Count != 1 {
		t.Errorf("ImagePullBackOff 另起一行，实际 %+v", backoff)
	}
}

// generateLegacyDedupKeyForTest 改版前的去重键 MD5(集群|类型|命名空间|名字|原因)：造「已有的旧行」用
func generateLegacyDedupKeyForTest(clusterID, kind, namespace, name, reason string) string {
	return fmt.Sprintf("%x", md5.Sum([]byte(strings.Join([]string{clusterID, kind, namespace, name, reason}, "|"))))
}

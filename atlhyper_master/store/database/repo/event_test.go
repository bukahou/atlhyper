package repo_test

import (
	"context"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

func warningEvent(count int32, last time.Time, message string) *database.ClusterEvent {
	return &database.ClusterEvent{
		DedupKey:          "key-1",
		ClusterID:         "c1",
		Namespace:         "default",
		Name:              "nginx.17a",
		Type:              "Warning",
		Reason:            "BackOff",
		Message:           message,
		InvolvedKind:      "Pod",
		InvolvedName:      "nginx",
		InvolvedNamespace: "default",
		FirstTimestamp:    last.Add(-time.Hour),
		LastTimestamp:     last,
		Count:             count,
	}
}

func storedEvent(t *testing.T, db *database.DB) *database.ClusterEvent {
	t.Helper()
	events, err := db.Event.ListByCluster(context.Background(), "c1", database.EventQueryOpts{})
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 {
		t.Fatalf("期望 1 行，实际 %d 行", len(events))
	}
	return events[0]
}

// 同一条事件随每份快照反复写入，次数必须保持 K8s 报告的值，不能越写越大。
func TestEventUpsert_RepeatedWriteKeepsCount(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	last := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	for i := 0; i < 5; i++ {
		if err := db.Event.UpsertBatch(ctx, []*database.ClusterEvent{warningEvent(3, last, "back-off")}); err != nil {
			t.Fatal(err)
		}
	}
	if got := storedEvent(t, db).Count; got != 3 {
		t.Errorf("重复写入 5 次后 count = %d, want 3", got)
	}
}

// 事件再次发生：次数跟随 K8s 增长，最后发生时间与消息更新。
func TestEventUpsert_FollowsGrowth(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	last := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	if err := db.Event.UpsertBatch(ctx, []*database.ClusterEvent{warningEvent(3, last, "back-off 10s")}); err != nil {
		t.Fatal(err)
	}
	if err := db.Event.UpsertBatch(ctx, []*database.ClusterEvent{warningEvent(7, last.Add(5*time.Minute), "back-off 40s")}); err != nil {
		t.Fatal(err)
	}
	got := storedEvent(t, db)
	if got.Count != 7 {
		t.Errorf("count = %d, want 7", got.Count)
	}
	if !got.LastTimestamp.Equal(last.Add(5 * time.Minute)) {
		t.Errorf("last_timestamp = %v, want %v", got.LastTimestamp, last.Add(5*time.Minute))
	}
	if got.Message != "back-off 40s" {
		t.Errorf("message = %q, want 最新一次的消息", got.Message)
	}
}

// 较旧的记录后到（K8s 事件过期后重新从 1 计数，或乱序）：次数、时间、消息都不回退。
func TestEventUpsert_OlderRecordDoesNotRegress(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	last := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	if err := db.Event.UpsertBatch(ctx, []*database.ClusterEvent{warningEvent(7, last, "back-off 40s")}); err != nil {
		t.Fatal(err)
	}
	if err := db.Event.UpsertBatch(ctx, []*database.ClusterEvent{warningEvent(1, last.Add(-10*time.Minute), "back-off 10s")}); err != nil {
		t.Fatal(err)
	}
	got := storedEvent(t, db)
	if got.Count != 7 {
		t.Errorf("count = %d, want 7（不回退）", got.Count)
	}
	if !got.LastTimestamp.Equal(last) {
		t.Errorf("last_timestamp = %v, want %v（不回退）", got.LastTimestamp, last)
	}
	if got.Message != "back-off 40s" {
		t.Errorf("message = %q, want 保留较新的消息", got.Message)
	}
}

// 来源主机：先前没记下（空）的行，后续写入带上主机名时补上；已知的不被空值覆盖。
func TestEventUpsert_BackfillsSourceHost(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	last := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)

	write := func(host string) {
		t.Helper()
		ev := warningEvent(3, last, "back-off")
		ev.SourceHost = host
		if err := db.Event.UpsertBatch(ctx, []*database.ClusterEvent{ev}); err != nil {
			t.Fatal(err)
		}
	}
	write("")
	write("node-a")
	if got := storedEvent(t, db).SourceHost; got != "node-a" {
		t.Fatalf("补写后 source_host = %q, want node-a", got)
	}
	write("")
	if got := storedEvent(t, db).SourceHost; got != "node-a" {
		t.Fatalf("空值不应覆盖已知主机，source_host = %q", got)
	}
}

// 超过上限时删最近一次发生得最早的；没超过的不动，别的集群不受影响
func TestEventDeleteOldest_KeepsNewest(t *testing.T) {
	db := openTestDB(t)
	ctx := context.Background()
	last := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for i, row := range []struct{ key, cluster string }{{"oldest", "c1"}, {"middle", "c1"}, {"newest", "c1"}, {"other", "c2"}} {
		event := warningEvent(1, last.Add(time.Duration(i)*time.Minute), "x")
		event.DedupKey, event.ClusterID = row.key, row.cluster
		if err := db.Event.UpsertBatch(ctx, []*database.ClusterEvent{event}); err != nil {
			t.Fatal(err)
		}
	}
	for _, step := range []struct {
		keep    int
		deleted int64
	}{{3, 0}, {1, 2}} {
		if n, err := db.Event.DeleteOldest(ctx, "c1", step.keep); err != nil || n != step.deleted {
			t.Fatalf("留 %d 条：删了 %d 条（%v），应为 %d", step.keep, n, err, step.deleted)
		}
	}
	if left := storedEvent(t, db); left.DedupKey != "newest" {
		t.Errorf("留下的是 %s，应为最新的", left.DedupKey)
	}
	if n, err := db.Event.CountByCluster(ctx, "c2"); err != nil || n != 1 {
		t.Errorf("别的集群剩 %d 条（%v），应为 1", n, err)
	}
}

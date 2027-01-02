package recurjournal_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/databasetest"
)

var epoch = time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)

func pendingAt(id string, at time.Time) database.PendingRecurrence {
	return database.PendingRecurrence{IncidentID: id, RecurredAt: at, State: "warning", EventType: "recurrence",
		EntityKey: "shop/pod/api-a", Detail: "复发 (风险 70)", JournaledAt: at.Add(time.Minute)}
}

// journalOf 主库是哪一种，就用那一种的复发日志（Engine.OpenRecurrenceJournal）：下面几条对每一种都要成立
func journalOf(t *testing.T, db *database.DB) database.RecurrenceJournal {
	t.Helper()
	j, _, err := db.Engine.OpenRecurrenceJournal(db)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = j.Close() })
	return j
}

func pending(t *testing.T, j database.RecurrenceJournal) (kept []string) {
	t.Helper()
	rows, err := j.ListPending(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range rows {
		kept = append(kept, r.IncidentID+"@"+database.Stamp(r.RecurredAt))
	}
	return kept
}

// 同一事件号 + 时刻只记一行；删不存在的不报错；按记下的先后读出
func TestJournal_KeyAndOrder(t *testing.T) {
	ctx := context.Background()
	j := journalOf(t, databasetest.Open(t))
	if kept := pending(t, j); len(kept) != 0 {
		t.Fatalf("新的库里没有要补的: %v", kept)
	}
	second := pendingAt("inc-2", epoch)
	second.JournaledAt = epoch.Add(2 * time.Minute)
	for _, p := range []database.PendingRecurrence{second, pendingAt("inc-1", epoch), pendingAt("inc-1", epoch), pendingAt("inc-1", epoch.Add(time.Hour))} {
		if err := j.RecordPending(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := pending(t, j), []string{"inc-1@2026-01-01T08:00:00Z", "inc-2@2026-01-01T08:00:00Z", "inc-1@2026-01-01T09:00:00Z"}; !slices.Equal(got, want) {
		t.Fatalf("三行（重复的只记一次），按记下的先后: %v", got)
	}

	if err := j.ClearPending(ctx, "inc-1", epoch); err != nil {
		t.Fatal(err)
	}
	if err := j.ClearPending(ctx, "inc-1", epoch); err != nil {
		t.Errorf("删不存在的不报错: %v", err)
	}
	if kept := pending(t, j); len(kept) != 2 {
		t.Errorf("删掉一行剩两行: %v", kept)
	}
}

// 同一时刻记下的按记的先后；同一次复发再记一遍不改先记的那一行
func TestJournal_SameMomentKeepsFirst(t *testing.T) {
	ctx := context.Background()
	j := journalOf(t, databasetest.Open(t))
	for _, id := range []string{"inc-9", "inc-1", "inc-5"} {
		if err := j.RecordPending(ctx, pendingAt(id, epoch)); err != nil {
			t.Fatal(err)
		}
	}
	again := pendingAt("inc-9", epoch)
	again.Detail, again.JournaledAt = "又记一次", epoch.Add(time.Hour)
	if err := j.RecordPending(ctx, again); err != nil {
		t.Fatal(err)
	}
	if got, want := pending(t, j), []string{"inc-9@2026-01-01T08:00:00Z", "inc-1@2026-01-01T08:00:00Z", "inc-5@2026-01-01T08:00:00Z"}; !slices.Equal(got, want) {
		t.Errorf("%v，应是 %v", got, want)
	}
}

// 关掉再打开（主控重启）：留着的行原样读回，时刻按秒。关掉复发日志不碰主库
func TestJournal_KeptAcrossReopen(t *testing.T) {
	ctx := context.Background()
	db := databasetest.Open(t)
	j := journalOf(t, db)
	want := pendingAt("inc-1", epoch.Add(500*time.Millisecond))
	if err := j.RecordPending(ctx, want); err != nil {
		t.Fatal(err)
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}
	if err := db.Conn.PingContext(ctx); err != nil {
		t.Fatalf("主库不该跟着关: %v", err)
	}
	rows, err := journalOf(t, db).ListPending(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf("留下的一行读回: %+v %v", rows, err)
	}
	want.RecurredAt, want.JournaledAt = epoch, epoch.Add(time.Minute)
	got := rows[0]
	got.RecurredAt, got.JournaledAt = got.RecurredAt.UTC(), got.JournaledAt.UTC()
	if got != want {
		t.Errorf("各项原样: %+v", got)
	}
}

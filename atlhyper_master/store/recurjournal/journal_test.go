package recurjournal

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

var epoch = time.Date(2026, 1, 1, 8, 0, 0, 0, time.UTC)

func pendingAt(id string, at time.Time) database.PendingRecurrence {
	return database.PendingRecurrence{IncidentID: id, RecurredAt: at, State: "warning", EventType: "recurrence",
		EntityKey: "shop/pod/api-a", Detail: "复发 (风险 70)", JournaledAt: at.Add(time.Minute)}
}

func schemaVersion(t *testing.T, j *Journal) int64 {
	t.Helper()
	var v int64
	if err := j.conn.QueryRow(`SELECT MAX(version_id) FROM goose_db_version`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestPathBeside(t *testing.T) {
	if got := PathBeside("/data/master.db"); got != filepath.Join("/data", FileName) {
		t.Errorf("主库旁边: %s", got)
	}
}

// 改版前的数据目录里没有日志库文件：打开时建出来、跑完迁移，没有要补的
func TestOpen_FreshFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), FileName)
	j, err := OpenRecurrenceJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("文件建出来了: %v", err)
	}
	if v := schemaVersion(t, j); v != 1 {
		t.Errorf("迁移到第 1 版: %d", v)
	}
	rows, err := j.ListPending(context.Background())
	if err != nil || len(rows) != 0 {
		t.Fatalf("空的: %v %v", rows, err)
	}
}

// 已有的日志库（上次停机时留了行）：再打开时迁移只核对、不重做，留下的行原样读回
func TestOpen_ExistingFileKeepsRows(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), FileName)
	j, err := OpenRecurrenceJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	want := pendingAt("inc-1", epoch.Add(500*time.Millisecond))
	if err := j.RecordPending(ctx, want); err != nil {
		t.Fatal(err)
	}
	if err := j.Close(); err != nil {
		t.Fatal(err)
	}

	j, err = OpenRecurrenceJournal(path)
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	if v := schemaVersion(t, j); v != 1 {
		t.Errorf("版本不变: %d", v)
	}
	rows, err := j.ListPending(ctx)
	if err != nil || len(rows) != 1 {
		t.Fatalf("留下的一行读回: %+v %v", rows, err)
	}
	got := rows[0]
	if got.IncidentID != "inc-1" || !got.RecurredAt.Equal(epoch) || got.State != want.State || got.EventType != want.EventType ||
		got.EntityKey != want.EntityKey || got.Detail != want.Detail || !got.JournaledAt.Equal(epoch.Add(time.Minute)) {
		t.Errorf("各项原样（时刻按秒）: %+v", got)
	}
}

// 同一事件号 + 时刻只记一行；删不存在的不报错；按记下的先后读出
func TestJournal_KeyAndOrder(t *testing.T) {
	ctx := context.Background()
	j, err := OpenRecurrenceJournal(filepath.Join(t.TempDir(), FileName))
	if err != nil {
		t.Fatal(err)
	}
	defer j.Close()
	second := pendingAt("inc-2", epoch)
	second.JournaledAt = epoch.Add(2 * time.Minute)
	for _, p := range []database.PendingRecurrence{second, pendingAt("inc-1", epoch), pendingAt("inc-1", epoch), pendingAt("inc-1", epoch.Add(time.Hour))} {
		if err := j.RecordPending(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	rows, err := j.ListPending(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, r := range rows {
		got = append(got, r.IncidentID+"@"+database.Stamp(r.RecurredAt))
	}
	want := []string{"inc-1@2026-01-01T08:00:00Z", "inc-2@2026-01-01T08:00:00Z", "inc-1@2026-01-01T09:00:00Z"}
	if len(got) != len(want) {
		t.Fatalf("三行（重复的只记一次）: %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("按记下的先后: %v", got)
		}
	}

	if err := j.ClearPending(ctx, "inc-1", epoch); err != nil {
		t.Fatal(err)
	}
	if err := j.ClearPending(ctx, "inc-1", epoch); err != nil {
		t.Errorf("删不存在的不报错: %v", err)
	}
	if rows, _ := j.ListPending(ctx); len(rows) != 2 {
		t.Errorf("删掉一行剩两行: %+v", rows)
	}
}

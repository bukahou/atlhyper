package atlhyper_master_v2

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"AtlHyper/atlhyper_master_v2/database/sqlite/recurjournal"
)

// 改版前的数据目录（只有主库）：复发日志库在主库旁边建出来
func TestOpenRecurrenceJournal_BesideMainDB(t *testing.T) {
	dir := t.TempDir()
	journal := openRecurrenceJournal(filepath.Join(dir, "master.db"))
	if journal == nil {
		t.Fatal("打得开时应返回日志库")
	}
	defer journal.Close()
	if _, err := os.Stat(filepath.Join(dir, recurjournal.FileName)); err != nil {
		t.Fatalf("建在主库旁边: %v", err)
	}
	if rows, err := journal.ListPending(context.Background()); err != nil || len(rows) != 0 {
		t.Fatalf("没有要补的: %v %v", rows, err)
	}
}

// 打不开（目录建不出来）：返回 nil，主控照常启动（复发只排在内存里，与没有日志时一样）
func TestOpenRecurrenceJournal_UnavailableReturnsNil(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "not-a-dir")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if journal := openRecurrenceJournal(filepath.Join(blocker, "master.db")); journal != nil {
		_ = journal.Close()
		t.Fatal("打不开时返回 nil")
	}
}

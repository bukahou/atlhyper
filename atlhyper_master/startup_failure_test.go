package atlhyper_master

import (
	"os"
	"path/filepath"
	"testing"

	"AtlHyper/atlhyper_master/store/recurjournal"
)

// 库打开之后有一步失败（这里是造检测时复发日志库写不进）：把库关上再返回。关上之后旁边不留 -wal、-shm
func TestNewMaster_ClosesDatabaseWhenALaterStepFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "master.db")
	cleanConfig(t, path, freePort(t))
	journal := recurjournal.PathBeside(path)
	made, err := recurjournal.OpenRecurrenceJournal(journal)
	if err != nil {
		t.Fatal(err)
	}
	if err := made.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(journal, 0o400); err != nil {
		t.Fatal(err)
	}
	if m, err := NewMaster(); err == nil {
		closeStores(m.database, m.recurJournal)
		t.Skip("这里拦不住写只读的文件（以 root 跑）")
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("库还没建就失败了，没测到：%v", err)
	}
	for _, left := range []string{path + "-wal", path + "-shm"} {
		if _, err := os.Stat(left); err == nil {
			t.Errorf("库没有关上：留下了 %s", filepath.Base(left))
		}
	}
}

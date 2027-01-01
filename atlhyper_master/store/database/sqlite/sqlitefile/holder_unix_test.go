//go:build linux || darwin

package sqlitefile

import (
	"path/filepath"
	"testing"
)

// 别的进程开着库（只是开着、没在读写）认得出，关掉之后就不算；没有这个文件不算开着
func TestHeldByOther(t *testing.T) {
	dir := t.TempDir()
	db := openShared(t, mainPath(dir))
	mustExec(t, db, `CREATE TABLE t (id INTEGER PRIMARY KEY)`)
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	expect := func(when string, want Holder) {
		t.Helper()
		got, err := HeldByOther(mainPath(dir))
		if err != nil || got != want {
			t.Errorf("%s：%+v（err=%v），want %+v", when, got, err, want)
		}
	}
	expect("没人开着", Holder{})
	cmd, stop := startHelper(t, "holder", dir)
	expect("另一个进程开着", Holder{Held: true, PID: cmd.Process.Pid})
	stop()
	expect("那个进程关掉了", Holder{})

	if got, err := HeldByOther(filepath.Join(dir, "nothing.db")); err != nil || got.Held {
		t.Errorf("没有这个文件：%+v（err=%v）", got, err)
	}
}

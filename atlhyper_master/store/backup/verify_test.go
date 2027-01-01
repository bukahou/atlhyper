package backup

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitefile"
)

func itoa(n int) string { return strconv.Itoa(n) }

func unsupportedHolder(string) (sqlitefile.Holder, error) {
	return sqlitefile.Holder{}, errors.ErrUnsupported
}

func copyBackup(t testing.TB, dir string) string {
	t.Helper()
	target := filepath.Join(t.TempDir(), "copy")
	if err := os.CopyFS(target, os.DirFS(dir)); err != nil {
		t.Fatal(err)
	}
	return target
}

func editManifest(t testing.TB, dir string, change func(map[string]any)) {
	t.Helper()
	path := filepath.Join(dir, ManifestName)
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(content, &m); err != nil {
		t.Fatal(err)
	}
	change(m)
	if content, err = json.Marshal(m); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
}

// flipByte 改掉文件正中间的一个字节（大小不变）
func flipByte(t testing.TB, path string) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	content[len(content)/2] ^= 0xff
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
}

// 坏掉的备份：核对得出，还原也不会动主控的库
func TestVerify_BrokenBackups(t *testing.T) {
	databasePath := newDataDir(t, "shop")
	backupDir := takeBackup(t, databasePath)
	original := snapshotTree(t, filepath.Dir(databasePath))
	firstFile := func(m map[string]any) map[string]any { return m["files"].([]any)[0].(map[string]any) }
	cases := map[string]func(dir string){
		"主库改了一个字节":  func(dir string) { flipByte(t, filepath.Join(dir, "master.db")) },
		"日志库改了一个字节": func(dir string) { flipByte(t, filepath.Join(dir, "incident-journal.db")) },
		"少了日志库":     func(dir string) { mustRemove(t, filepath.Join(dir, "incident-journal.db")) },
		"没有说明":      func(dir string) { mustRemove(t, filepath.Join(dir, ManifestName)) },
		"说明只有一半": func(dir string) {
			if err := os.Truncate(filepath.Join(dir, ManifestName), 40); err != nil {
				t.Fatal(err)
			}
		},
		"不是备份的说明": func(dir string) { editManifest(t, dir, func(m map[string]any) { m["format"] = "别的" }) },
		"没有格式版本":  func(dir string) { editManifest(t, dir, func(m map[string]any) { delete(m, "formatVersion") }) },
		"时刻读不出":   func(dir string) { editManifest(t, dir, func(m map[string]any) { m["takenAt"] = "昨天" }) },
		"清单是空的":   func(dir string) { editManifest(t, dir, func(m map[string]any) { m["files"] = []any{} }) },
		"文件名指到别处": func(dir string) {
			if err := os.Rename(filepath.Join(dir, "master.db"), filepath.Join(dir, "..", "elsewhere.db")); err != nil {
				t.Fatal(err)
			}
			editManifest(t, dir, func(m map[string]any) { firstFile(m)["name"] = "../elsewhere.db" })
		},
		"同一个库写了两遍": func(dir string) {
			editManifest(t, dir, func(m map[string]any) { m["files"] = append(m["files"].([]any), firstFile(m)) })
		},
		"表结构版本对不上": func(dir string) { editManifest(t, dir, func(m map[string]any) { firstFile(m)["schemaVersion"] = 1 }) },
	}
	for name, breakIt := range cases {
		dir := copyBackup(t, backupDir)
		breakIt(dir)
		_, err := Verify(context.Background(), dir, currentProgram(t))
		requireProblem(t, "核对："+name, err, CodeBackupInvalid, "")
		_, err = Restore(context.Background(), restoreRequest(t, databasePath, dir))
		requireProblem(t, "还原："+name, err, CodeBackupInvalid, DataUnchanged)
	}
	requireSameTree(t, "都没还原", filepath.Dir(databasePath), original)

	if _, err := Verify(context.Background(), filepath.Join(t.TempDir(), "没有这个目录"), currentProgram(t)); err == nil {
		t.Error("目录不存在时应报错")
	}
}

func mustRemove(t testing.TB, path string) {
	t.Helper()
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
}

// 校验和对得上、库本身坏了（做备份的机器内存或磁盘有问题）：完整性检查认得出
func TestVerify_DamagedDatabaseWithMatchingChecksum(t *testing.T) {
	dir := copyBackup(t, takeBackup(t, newDataDir(t, "shop")))
	path := filepath.Join(dir, "master.db")
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	clear(content[len(content)/4 : len(content)/2])
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
	_, sum, err := digestFile(context.Background(), path)
	if err != nil {
		t.Fatal(err)
	}
	editManifest(t, dir, func(m map[string]any) { m["files"].([]any)[0].(map[string]any)["sha256"] = sum })
	_, err = Verify(context.Background(), dir, currentProgram(t))
	problem := requireProblem(t, "库坏了", err, CodeBackupInvalid, "")
	if !errors.Is(problem, sqlitefile.ErrDamaged) {
		t.Errorf("应当是完整性检查认出来的：%v", problem)
	}
}

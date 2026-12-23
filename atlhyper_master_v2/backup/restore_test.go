package backup

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master_v2/database/sqlite/recurjournal"
)

func restoreRequest(t testing.TB, databasePath, backupDir string) RestoreRequest {
	t.Helper()
	return RestoreRequest{DatabasePath: databasePath, BackupDir: backupDir, Program: currentProgram(t)}
}

// 备份之后主控又写了，而且没正常停（旁边留着 -wal）：还原后两个库都是备份那一刻的，
// 原来的文件一个不少、一字不差地在旁边的目录里，附属文件跟着走
func TestRestore_RoundTrip(t *testing.T) {
	databasePath := newDataDir(t, "shop")
	dataDir := filepath.Dir(databasePath)
	backupDir := takeBackup(t, databasePath)
	backupBefore := snapshotTree(t, backupDir)
	writeMarker(t, databasePath, "checkout")
	for _, name := range []string{"main.db-wal", "main.db-shm", "incident-journal.db-wal"} {
		if err := os.WriteFile(filepath.Join(dataDir, name), []byte("上次没正常停留下的"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(dataDir, "别人的文件"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	original := snapshotTree(t, dataDir)

	restored, err := Restore(context.Background(), restoreRequest(t, databasePath, backupDir))
	if err != nil {
		t.Fatal(err)
	}
	if main, journal := readMarker(t, databasePath); main != "shop" || journal != "shop" {
		t.Errorf("还原后是 %s / %s，want 备份那一刻的 shop / shop", main, journal)
	}
	info, err := os.Stat(databasePath)
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("还原的库权限 %v（err=%v），want 0600", info.Mode(), err)
	}
	if restored.UndidUnfinished || filepath.Dir(restored.PreviousDir) != dataDir || strings.HasSuffix(restored.PreviousDir, unfinishedSuffix) {
		t.Errorf("结果不对：%+v", restored)
	}

	previous := snapshotTree(t, restored.PreviousDir)
	for name, state := range original {
		if name == "." || name == "别人的文件" {
			continue
		}
		if previous[name] != state {
			t.Errorf("原来的 %s 没有原样留在旁边：%q → %q", name, state, previous[name])
		}
	}
	if _, moved := previous["别人的文件"]; moved {
		t.Error("不归主控的文件不该挪走")
	}
	var record switchRecord
	content, err := os.ReadFile(filepath.Join(restored.PreviousDir, previousRecord))
	if err != nil || json.Unmarshal(content, &record) != nil || record.BackupDir != backupDir || len(record.Files) != 5 {
		t.Errorf("旁边的目录里要写明来历：%s（err=%v）", content, err)
	}
	if got := directoryNames(t, dataDir); len(got) != 4 { // 两个库、别人的文件、原来的库
		t.Errorf("数据目录里是 %v", got)
	}
	requireSameTree(t, "还原之后的备份目录", backupDir, backupBefore)
}

// 同一秒里还原两次：两次挪走的分开放
func TestRestore_TwiceInSameSecond(t *testing.T) {
	databasePath := newDataDir(t, "shop")
	backupDir := takeBackup(t, databasePath)
	r := realRestorer()
	r.now = func() time.Time { return time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC) }
	var previous []string
	for range 2 {
		restored, err := r.restore(context.Background(), restoreRequest(t, databasePath, backupDir))
		if err != nil {
			t.Fatal(err)
		}
		previous = append(previous, filepath.Base(restored.PreviousDir))
	}
	if previous[0] != "before-restore-20261201T000000Z" || previous[1] != "before-restore-20261201T000000Z-2" {
		t.Errorf("挪到了 %v", previous)
	}
}

// 新的空卷（或目录还没有）：直接放好，不留空的「原来的库」
func TestRestore_IntoEmptyDirectory(t *testing.T) {
	backupDir := takeBackup(t, newDataDir(t, "shop"))
	for _, databasePath := range []string{filepath.Join(t.TempDir(), "other.db"), filepath.Join(t.TempDir(), "还没有", "other.db")} {
		restored, err := Restore(context.Background(), restoreRequest(t, databasePath, backupDir))
		if err != nil {
			t.Fatal(err)
		}
		if main, journal := readMarker(t, databasePath); main != "shop" || journal != "shop" {
			t.Errorf("还原后是 %s / %s", main, journal)
		}
		if got := directoryNames(t, filepath.Dir(databasePath)); restored.PreviousDir != "" || len(got) != 2 {
			t.Errorf("PreviousDir=%q，目录里是 %v，want 只有两个库", restored.PreviousDir, got)
		}
	}
}

// 备份里没有复发日志库：现有的那个也要挪走。留着的话，主控启动时会把备份之后的复发补写进旧的主库
func TestRestore_BackupWithoutJournal(t *testing.T) {
	databasePath := newDataDir(t, "shop")
	journalPath := recurjournal.PathBeside(databasePath)
	if err := os.Remove(journalPath); err != nil {
		t.Fatal(err)
	}
	backupDir := takeBackup(t, databasePath)
	writeMarker(t, databasePath, "checkout")
	restored, err := Restore(context.Background(), restoreRequest(t, databasePath, backupDir))
	if err != nil {
		t.Fatal(err)
	}
	if found, err := exists(journalPath); err != nil || found {
		t.Errorf("现有的复发日志库还在原位（err=%v）", err)
	}
	if found, err := exists(filepath.Join(restored.PreviousDir, recurjournal.FileName)); err != nil || !found {
		t.Errorf("现有的复发日志库没有留在旁边（err=%v）", err)
	}
}

// 主控还开着：拒绝，说得出是哪个进程，什么都没动；停掉之后就能做
func TestRestore_RefusesWhileDatabaseOpen(t *testing.T) {
	databasePath := newDataDir(t, "shop")
	backupDir := takeBackup(t, databasePath)
	pid, release := holdOpen(t, databasePath)
	original := snapshotTree(t, filepath.Dir(databasePath))
	_, err := Restore(context.Background(), restoreRequest(t, databasePath, backupDir))
	problem := requireProblem(t, "主控开着", err, CodeDatabaseInUse, DataUnchanged)
	if !strings.Contains(problem.Message, "进程 "+itoa(pid)) {
		t.Errorf("要说出是哪个进程：%s", problem.Message)
	}
	requireSameTree(t, "拒绝之后", filepath.Dir(databasePath), original)

	release()
	if _, err := Restore(context.Background(), restoreRequest(t, databasePath, backupDir)); err != nil {
		t.Errorf("停掉之后：%v", err)
	}
}

// 换库的标记放好之后才发现主控刚启动：退回原样
func TestRestore_DatabaseOpenedJustBeforeSwitch(t *testing.T) {
	databasePath := newDataDir(t, "shop")
	backupDir := takeBackup(t, databasePath)
	original := snapshotTree(t, filepath.Dir(databasePath))
	r := realRestorer()
	r.now = func() time.Time { // 换库开始时取时刻：正好在第一次检查之后、第二次之前
		holdOpen(t, databasePath)
		return time.Now()
	}
	_, err := r.restore(context.Background(), restoreRequest(t, databasePath, backupDir))
	requireProblem(t, "换库前主控启动了", err, CodeDatabaseInUse, DataUnchanged)
	for name := range original { // 主控刚打开过，-shm、-wal 会在；只比两个库
		if strings.HasSuffix(name, ".db") {
			if got := snapshotTree(t, filepath.Dir(databasePath)); got[name] != original[name] {
				t.Errorf("%s 变了", name)
			}
		}
	}
	if name, err := UnfinishedRestore(databasePath); err != nil || name != "" {
		t.Errorf("还留着换到一半的标记 %q（err=%v）", name, err)
	}
}

// 备份比程序新：主库、复发日志库、备份格式三样各自都拒绝；备份更旧的照常
func TestRestore_RefusesNewerBackup(t *testing.T) {
	databasePath := newDataDir(t, "shop")
	backupDir := takeBackup(t, databasePath)
	original := snapshotTree(t, filepath.Dir(databasePath))
	for _, role := range roles {
		request := restoreRequest(t, databasePath, backupDir)
		request.Program.SchemaVersions[role]--
		_, err := Restore(context.Background(), request)
		requireProblem(t, string(role), err, CodeBackupNewer, DataUnchanged)
		if verified, err := Verify(context.Background(), backupDir, request.Program); err != nil || verified.Newer == "" {
			t.Errorf("%s：核对应当通过，并说明这版程序还原不了（err=%v，newer=%q）", role, err, verified.Newer)
		}
	}

	newerFormat := copyBackup(t, backupDir)
	editManifest(t, newerFormat, func(m map[string]any) { m["formatVersion"] = manifestVersion + 1 })
	_, err := Restore(context.Background(), restoreRequest(t, databasePath, newerFormat))
	problem := requireProblem(t, "备份格式", err, CodeBackupNewer, DataUnchanged)
	if !strings.Contains(problem.Message, "格式版本 2") {
		t.Errorf("要说清新在哪：%s", problem.Message)
	}
	requireSameTree(t, "拒绝之后", filepath.Dir(databasePath), original)

	request := restoreRequest(t, databasePath, backupDir)
	request.Program.SchemaVersions[RoleMain]++
	if _, err := Restore(context.Background(), request); err != nil {
		t.Errorf("备份比程序旧时应照常还原：%v", err)
	}
}

func TestRestore_OtherRefusals(t *testing.T) {
	databasePath := newDataDir(t, "shop")
	dataDir := filepath.Dir(databasePath)
	backupDir := takeBackup(t, databasePath)
	original := snapshotTree(t, dataDir)

	t.Run("空间不够", func(t *testing.T) {
		r := realRestorer()
		r.freeBytes = func(string) (int64, error) { return spaceReserve, nil }
		_, err := r.restore(context.Background(), restoreRequest(t, databasePath, backupDir))
		requireProblem(t, "空间不够", err, CodeNoSpace, DataUnchanged)
	})
	t.Run("动手之前被停掉", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		r := realRestorer()
		r.freeBytes = func(dir string) (int64, error) { cancel(); return freeBytes(dir) }
		_, err := r.restore(ctx, restoreRequest(t, databasePath, backupDir))
		requireProblem(t, "被停掉", err, CodeInterrupted, DataUnchanged)
	})
	t.Run("另一个还原正在做", func(t *testing.T) {
		unlock, err := lockDataDir(dataDir)
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
		_, err = Restore(context.Background(), restoreRequest(t, databasePath, backupDir))
		requireProblem(t, "另一个还原", err, CodeRestoreRunning, DataUnchanged)
	})
	t.Run("数据目录只读", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root 不受目录权限限制")
		}
		if err := os.Chmod(dataDir, 0o500); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(dataDir, 0o755)
		_, err := Restore(context.Background(), restoreRequest(t, databasePath, backupDir))
		requireProblem(t, "只读", err, CodeNotWritable, DataUnchanged)
	})
	t.Run("平台判断不了主控开没开着", func(t *testing.T) {
		r := realRestorer()
		r.heldByOther = unsupportedHolder
		_, err := r.restore(context.Background(), restoreRequest(t, databasePath, backupDir))
		requireProblem(t, "判断不了", err, CodeUnsupported, DataUnchanged)
	})
	requireSameTree(t, "都拒绝之后", dataDir, original)
}

var errRename = errors.New("改名失败")

// 换库中间任何一步失败：退回原样，一个字节、一个多余的文件都没有
func TestRestore_EveryStepFailureRollsBack(t *testing.T) {
	databasePath := newDataDir(t, "shop")
	dataDir := filepath.Dir(databasePath)
	backupDir := takeBackup(t, databasePath)
	writeMarker(t, databasePath, "checkout")
	if err := os.WriteFile(databasePath+"-wal", []byte("上次没正常停留下的"), 0o600); err != nil {
		t.Fatal(err)
	}
	original := snapshotTree(t, dataDir)

	steps := 0
	for failAt := 1; ; failAt++ {
		r := realRestorer()
		calls := 0
		r.rename = func(oldPath, newPath string) error {
			if calls++; calls == failAt {
				return errRename
			}
			return os.Rename(oldPath, newPath)
		}
		_, err := r.restore(context.Background(), restoreRequest(t, databasePath, backupDir))
		if err == nil {
			break
		}
		steps++
		problem := requireProblem(t, "第 "+itoa(failAt)+" 次改名失败", err, CodeFailed, DataUnchanged)
		if !errors.Is(problem, errRename) {
			t.Errorf("原因丢了：%v", problem)
		}
		requireSameTree(t, "第 "+itoa(failAt)+" 次改名失败之后", dataDir, original)
	}
	if steps != 6 { // 挪走 3 个、放上 2 个、收尾 1 次
		t.Errorf("只有 %d 步失败过，want 6", steps)
	}
	if main, _ := readMarker(t, databasePath); main != "shop" {
		t.Errorf("最后一次没有失败，应还原成功，实际 %s", main)
	}
}

// 原来没有库时失败：放上来的也要删掉，目录还是空的
func TestRestore_FailureIntoEmptyDirectoryLeavesNothing(t *testing.T) {
	backupDir := takeBackup(t, newDataDir(t, "shop"))
	for failAt := 1; failAt <= 3; failAt++ { // 放上 2 个、收尾 1 次
		dataDir := t.TempDir()
		r := realRestorer()
		calls := 0
		r.rename = func(oldPath, newPath string) error {
			if calls++; calls == failAt {
				return errRename
			}
			return os.Rename(oldPath, newPath)
		}
		_, err := r.restore(context.Background(), restoreRequest(t, filepath.Join(dataDir, "main.db"), backupDir))
		requireProblem(t, "失败", err, CodeFailed, DataUnchanged)
		if got := directoryNames(t, dataDir); len(got) != 0 {
			t.Errorf("第 %d 次改名失败之后目录里有 %v", failAt, got)
		}
	}
}

// 已经开始换库时收到停止信号：做完，不停在中间
func TestRestore_StopSignalDuringSwitchFinishes(t *testing.T) {
	databasePath := newDataDir(t, "shop")
	backupDir := takeBackup(t, databasePath)
	writeMarker(t, databasePath, "checkout")
	ctx, cancel := context.WithCancel(context.Background())
	r := realRestorer()
	r.rename = func(oldPath, newPath string) error {
		cancel()
		return os.Rename(oldPath, newPath)
	}
	if _, err := r.restore(ctx, restoreRequest(t, databasePath, backupDir)); err != nil {
		t.Fatal(err)
	}
	if main, journal := readMarker(t, databasePath); main != "shop" || journal != "shop" {
		t.Errorf("还原后是 %s / %s", main, journal)
	}
}

// 核对过之后、复制之前备份被人改了：复制进来的对不上，不动主控的库
func TestRestore_BackupChangedMidway(t *testing.T) {
	databasePath := newDataDir(t, "shop")
	backupDir := takeBackup(t, databasePath)
	original := snapshotTree(t, filepath.Dir(databasePath))
	r := realRestorer()
	r.freeBytes = func(dir string) (int64, error) {
		flipByte(t, filepath.Join(backupDir, "incident-journal.db"))
		return freeBytes(dir)
	}
	r.rename = func(oldPath, newPath string) error {
		t.Errorf("还没核对完就开始换库了：%s → %s", oldPath, newPath)
		return os.Rename(oldPath, newPath)
	}
	_, err := r.restore(context.Background(), restoreRequest(t, databasePath, backupDir))
	requireProblem(t, "备份变了", err, CodeBackupInvalid, DataUnchanged)
	requireSameTree(t, "之后", filepath.Dir(databasePath), original)
}

// 换好之后核对不过（如存储写坏了）：退回原样
func TestRestore_PlacedCopyDamagedRollsBack(t *testing.T) {
	databasePath := newDataDir(t, "shop")
	backupDir := takeBackup(t, databasePath)
	writeMarker(t, databasePath, "checkout")
	original := snapshotTree(t, filepath.Dir(databasePath))
	r := realRestorer()
	r.rename = func(oldPath, newPath string) error {
		if err := os.Rename(oldPath, newPath); err != nil {
			return err
		}
		if strings.Contains(oldPath, restoreWorkPrefix) && newPath == databasePath {
			flipByte(t, newPath)
		}
		return nil
	}
	_, err := r.restore(context.Background(), restoreRequest(t, databasePath, backupDir))
	requireProblem(t, "放好的库坏了", err, CodeBackupInvalid, DataUnchanged)
	requireSameTree(t, "退回之后", filepath.Dir(databasePath), original)
}

// 失败之后退也退不回去：说清楚停在一半、原来的库在哪，主控认得出；排除之后再跑一次就好，原来的库还在
func TestRestore_RollbackFailureIsRecoverable(t *testing.T) {
	databasePath := newDataDir(t, "shop")
	dataDir := filepath.Dir(databasePath)
	backupDir := takeBackup(t, databasePath)
	writeMarker(t, databasePath, "checkout")
	original := snapshotTree(t, dataDir)
	cases := map[string]func(call int) bool{
		"挪走第二个起都失败":     func(call int) bool { return call >= 2 },
		"放上第一个起都失败":     func(call int) bool { return call >= 3 },
		"放上第二个起都失败":     func(call int) bool { return call >= 4 },
		"收尾起都失败":        func(call int) bool { return call >= 5 },
		"收尾失败，退回到一半又失败": func(call int) bool { return call == 5 || call >= 7 },
	}
	for name, fails := range cases {
		r := realRestorer()
		calls := 0
		r.rename = func(oldPath, newPath string) error {
			if calls++; fails(calls) {
				return errRename
			}
			return os.Rename(oldPath, newPath)
		}
		_, err := r.restore(context.Background(), restoreRequest(t, databasePath, backupDir))
		problem := requireProblem(t, name, err, CodeRestoreHalfDone, DataUnfinished)
		marker, err := UnfinishedRestore(databasePath)
		if err != nil || marker == "" || !strings.Contains(problem.Message, marker) {
			t.Fatalf("%s：标记 %q（err=%v），说明 %s", name, marker, err, problem.Message)
		}

		s, err := resumeSwitchover(dataFilesOf(databasePath), marker, os.Rename)
		if err != nil {
			t.Fatal(err)
		}
		if err := s.undo(); err != nil {
			t.Fatal(err)
		}
		requireSameTree(t, name+"，再退一次之后", dataDir, original)
	}
}

// 换库中间任何一步被强行杀掉：再跑一次就好，得到备份的内容，原来的库还在旁边；
// 停在一半时标记在（主控据此拒绝启动），没有标记时原来的库还在原位
func TestRestore_KilledAtEveryStep(t *testing.T) {
	sawUnfinished := 0
	for killAt := 1; killAt <= 6; killAt++ {
		databasePath := newDataDir(t, "shop")
		dataDir := filepath.Dir(databasePath)
		backupDir := takeBackup(t, databasePath)
		writeMarker(t, databasePath, "checkout")
		original := snapshotTree(t, dataDir)

		out, err := helperCommand("restore-killed", databasePath, backupDir, killAt).CombinedOutput()
		if killAt == 6 { // 挪走 2 个、放上 2 个、收尾 1 次：第 6 次不存在，这一遍做完了
			if err != nil {
				t.Fatalf("没有被杀的那一遍：%v %s", err, out)
			}
			continue
		}
		if err == nil {
			t.Fatalf("第 %d 次改名前应被杀掉", killAt)
		}
		name, err := UnfinishedRestore(databasePath)
		if err != nil {
			t.Fatal(err)
		}
		if name != "" {
			sawUnfinished++
		} else if main, journal := readMarker(t, databasePath); main != "checkout" || journal != "checkout" {
			t.Errorf("第 %d 次改名前被杀：没有标记，而原来的库不在原位（%s / %s）", killAt, main, journal)
		}

		restored, err := Restore(context.Background(), restoreRequest(t, databasePath, backupDir))
		if err != nil {
			t.Fatalf("第 %d 次改名前被杀，再跑一次：%v", killAt, err)
		}
		if restored.UndidUnfinished != (name != "") {
			t.Errorf("UndidUnfinished=%v，标记 %q", restored.UndidUnfinished, name)
		}
		if main, journal := readMarker(t, databasePath); main != "shop" || journal != "shop" {
			t.Errorf("第 %d 次：再跑一次后是 %s / %s", killAt, main, journal)
		}
		previous := snapshotTree(t, restored.PreviousDir)
		for _, file := range []string{"main.db", "incident-journal.db"} {
			if previous[file] != original[file] {
				t.Errorf("第 %d 次：原来的 %s 没有原样留着", killAt, file)
			}
		}
		if got := directoryNames(t, dataDir); len(got) != 3 {
			t.Errorf("第 %d 次：数据目录里留下了别的 %v", killAt, got)
		}
	}
	if sawUnfinished != 5 {
		t.Errorf("被杀 5 次，只有 %d 次留下标记", sawUnfinished)
	}
}

// 标记刚建好、记录还没写完就被打断：原来的库都在原位，退回时不能动它们
func TestResumeSwitchover_RecordNotWritten(t *testing.T) {
	databasePath := newDataDir(t, "shop")
	backupDir := takeBackup(t, databasePath)
	writeMarker(t, databasePath, "checkout")
	marker := filepath.Join(filepath.Dir(databasePath), previousPrefix+"20261201T000000Z"+unfinishedSuffix)
	if err := os.Mkdir(marker, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(marker, previousRecord), []byte(`{"files":["ma`), 0o600); err != nil {
		t.Fatal(err)
	}
	restored, err := Restore(context.Background(), restoreRequest(t, databasePath, backupDir))
	if err != nil || !restored.UndidUnfinished {
		t.Fatalf("%+v（err=%v）", restored, err)
	}
	if main, journal := readMarker(t, filepath.Join(restored.PreviousDir, "main.db")); main != "checkout" || journal != "checkout" {
		t.Errorf("原来的库没留住：%s / %s", main, journal)
	}

	// 记录读不出来、原来的库却已经挪进去了：不猜，停下
	if err := os.Rename(restored.PreviousDir, restored.PreviousDir+unfinishedSuffix); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(restored.PreviousDir+unfinishedSuffix, previousRecord), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	original := snapshotTree(t, filepath.Dir(databasePath))
	_, err = Restore(context.Background(), restoreRequest(t, databasePath, backupDir))
	requireProblem(t, "记录没了", err, CodeRestoreHalfDone, DataUnfinished)
	requireSameTree(t, "停下之后", filepath.Dir(databasePath), original)
}

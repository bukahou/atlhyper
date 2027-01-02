package backup

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"AtlHyper/atlhyper_master/store/backup"
	"AtlHyper/atlhyper_master/store/database/databasetest"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqliteconn"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
)

// run 执行一次子命令
func run(args ...string) (exit int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	exit = Run(args, &out, &errOut)
	return exit, out.String(), errOut.String()
}

// runJSON 执行一次带 --json 的子命令；stdout 须恰好是一个 JSON
func runJSON(t *testing.T, args ...string) (exit int, got map[string]any) {
	t.Helper()
	exit, stdout, _ := run(append(args, "--json")...)
	decoder := json.NewDecoder(strings.NewReader(stdout))
	if err := decoder.Decode(&got); err != nil || decoder.More() {
		t.Fatalf("%v 的输出不是一个 JSON：%q（err=%v）", args, stdout, err)
	}
	return exit, got
}

// useDatabase 造一个停着的主控的库，用 MASTER_DB_PATH 指过去；别的配置（含必填的密钥）都没有
func useDatabase(t *testing.T) (databasePath string) {
	t.Helper()
	for _, entry := range os.Environ() {
		if name, _, _ := strings.Cut(entry, "="); strings.HasPrefix(name, "MASTER_") {
			t.Setenv(name, "")
		}
	}
	databasePath = filepath.Join(t.TempDir(), "main.db")
	if err := sqlitetest.OpenAt(t, databasePath).Conn.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MASTER_DB_PATH", databasePath)
	return databasePath
}

// 三个命令走一遍：退出码 0，给人看的说清在哪、哪一刻、敏感内容与密钥
func TestRun_BackupVerifyRestore(t *testing.T) {
	databasePath := useDatabase(t)
	dir := filepath.Join(t.TempDir(), "b1")

	exit, stdout, stderr := run("backup", dir)
	if exit != 0 || stderr != "" {
		t.Fatalf("backup：退出码 %d，stderr %q", exit, stderr)
	}
	for _, want := range []string{dir, "master.db", "表结构版本", backup.SensitiveNote, backup.KeyNote} {
		if !strings.Contains(stdout, want) {
			t.Errorf("backup 的输出里没有 %q：\n%s", want, stdout)
		}
	}
	if exit, stdout, _ := run("backup", "verify", dir); exit != 0 || !strings.Contains(stdout, "备份完好") {
		t.Errorf("backup verify：退出码 %d\n%s", exit, stdout)
	}
	exit, stdout, stderr = run("restore", dir)
	if exit != 0 || stderr != "" {
		t.Fatalf("restore：退出码 %d，stderr %q", exit, stderr)
	}
	if strings.Contains(stdout, "份方案") {
		t.Errorf("没有没做完的方案时不提：\n%s", stdout)
	}
	for _, want := range []string{databasePath, filepath.Join(filepath.Dir(databasePath), "before-restore-"), "MASTER_ENCRYPTION_KEY", "吊销的令牌"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("restore 的输出里没有 %q：\n%s", want, stdout)
		}
	}
}

// 备份里有没做完的方案（已批准、还没结束的）：还原后说清有几份、主控起来后会怎么处理；没有时不提
func TestRun_RestoreTellsUnfinishedPlans(t *testing.T) {
	databasePath := useDatabase(t)
	db, err := sqliteconn.OpenFile(databasePath)
	if err != nil {
		t.Fatal(err)
	}
	for i, status := range []string{"watching", "rolling_back", "executing", "succeeded", "proposed"} {
		if _, err := db.Exec(`INSERT INTO action_plans (id, cluster_id, source, title, change_json, watch_seconds, reversible, target_key, status, created_at, updated_at)
			VALUES (?, 'c1', 'manual', '', '{}', 600, 1, ?, ?, '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z')`,
			fmt.Sprintf("p%d", i), fmt.Sprintf("shop/deployment/checkout-%d", i), status); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "b1")
	if exit, _, stderr := run("backup", dir); exit != 0 {
		t.Fatal(stderr)
	}
	exit, stdout, stderr := run("restore", dir)
	if exit != 0 || !strings.Contains(stdout, "3 份方案") || !strings.Contains(stdout, "待核实") {
		t.Errorf("应当说有 3 份没做完、会标待核实：%d %s\n%s", exit, stderr, stdout)
	}
	exit, got := runJSON(t, "restore", dir)
	result, _ := got["result"].(map[string]any)
	if exit != 0 || result["unfinishedPlans"] != float64(3) {
		t.Errorf("JSON 里也要有：%v", got)
	}
}

func TestRun_JSON(t *testing.T) {
	databasePath := useDatabase(t)
	dir := filepath.Join(t.TempDir(), "b1")

	exit, got := runJSON(t, "backup", dir)
	result, _ := got["result"].(map[string]any)
	manifest, _ := result["manifest"].(map[string]any)
	if exit != 0 || got["ok"] != true || got["command"] != "backup" || result["dir"] != dir || manifest["takenAt"] == nil {
		t.Errorf("backup：退出码 %d，%v", exit, got)
	}
	if notes, _ := got["notes"].([]any); len(notes) != 2 {
		t.Errorf("敏感内容与密钥的说明也要在 JSON 里：%v", got["notes"])
	}

	exit, got = runJSON(t, "backup", dir) // 已经有了
	failure, _ := got["error"].(map[string]any)
	if exit != exitRefused || got["ok"] != false || failure["code"] != "target_exists" || failure["message"] == "" {
		t.Errorf("同名：退出码 %d，%v", exit, got)
	}

	if err := os.Remove(filepath.Join(dir, "master.db")); err != nil {
		t.Fatal(err)
	}
	exit, got = runJSON(t, "restore", dir)
	failure, _ = got["error"].(map[string]any)
	if exit != exitBadData || failure["code"] != "backup_invalid" || failure["dataState"] != "unchanged" {
		t.Errorf("坏的备份：退出码 %d，%v", exit, got)
	}

	exit, got = runJSON(t, "backup") // 参数不对也是 JSON
	failure, _ = got["error"].(map[string]any)
	if exit != exitUsage || failure["code"] != "usage" {
		t.Errorf("少了目录：退出码 %d，%v", exit, got)
	}
	if _, err := os.Stat(databasePath); err != nil {
		t.Error(err)
	}
}

func TestRun_Usage(t *testing.T) {
	useDatabase(t)
	cases := []struct {
		name string
		args []string
		exit int
	}{
		{"不认识的子命令", []string{"bakcup", "/x"}, exitUsage},
		{"以为是启动参数", []string{"--port=1"}, exitUsage},
		{"没写目录", []string{"backup"}, exitUsage},
		{"verify 没写目录", []string{"backup", "verify"}, exitUsage},
		{"写了两个目录", []string{"restore", "/x", "/y"}, exitUsage},
		{"目录是空的（变量没展开）", []string{"backup", ""}, exitUsage},
		{"不认识的开关", []string{"backup", "--force", "/x"}, exitUsage},
		{"帮助", []string{"--help"}, exitOK},
		{"子命令的帮助", []string{"restore", "--help"}, exitOK},
	}
	for _, c := range cases {
		exit, stdout, stderr := run(c.args...)
		if exit != c.exit {
			t.Errorf("%s：退出码 %d，want %d", c.name, exit, c.exit)
		}
		if c.exit == exitOK && (!strings.Contains(stdout, "退出码") || stderr != "") {
			t.Errorf("%s：帮助要写到 stdout", c.name)
		}
		if c.exit != exitOK && (stdout != "" || stderr == "") {
			t.Errorf("%s：出错的说明要写到 stderr，stdout %q", c.name, stdout)
		}
	}
}

func init() { databasetest.RegisterElsewhere() }

// 数据库配置写错时按参数不对退出，并指出变量名
func TestRun_BadConfig(t *testing.T) {
	useDatabase(t)
	t.Setenv("MASTER_DB_TYPE", "postgres")
	if exit, _, stderr := run("backup", filepath.Join(t.TempDir(), "b1")); exit != exitUsage || !strings.Contains(stderr, "MASTER_DB_TYPE") {
		t.Errorf("退出码 %d，%s", exit, stderr)
	}
	// 认得、但不由本程序备份的数据库：一样拒绝
	t.Setenv("MASTER_DB_TYPE", "elsewhere")
	if exit, _, stderr := run("backup", filepath.Join(t.TempDir(), "b2")); exit != exitUsage || !strings.Contains(stderr, "MASTER_DB_TYPE 是 elsewhere，备份与还原只支持 sqlite") {
		t.Errorf("退出码 %d，%s", exit, stderr)
	}
	t.Setenv("MASTER_DB_TYPE", "")
	t.Setenv("MASTER_AUDIT_RETENTION", "很久")
	if exit, _, stderr := run("restore", t.TempDir()); exit != exitUsage || !strings.Contains(stderr, "MASTER_AUDIT_RETENTION") {
		t.Errorf("退出码 %d，%s", exit, stderr)
	}
}

// 主库在装的人自己的 MySQL 或 TiDB 里：备份与还原都不做，说清用什么代替；不去连它，也不把连接地址说出来
func TestRun_DatabaseOfYourOwn(t *testing.T) {
	t.Setenv("MASTER_DB_TYPE", "mysql")
	t.Setenv("MASTER_DB_DSN", "atlhyper:test-only-password@tcp(192.0.2.1:3306)/atlhyper")
	target := filepath.Join(t.TempDir(), "b1")
	for _, args := range [][]string{{"backup", target}, {"restore", t.TempDir()}, {"backup", "--json", target}} {
		exit, stdout, stderr := run(args...)
		said := stdout + stderr
		if exit != exitUsage || !strings.Contains(said, "MASTER_DB_TYPE 是 mysql") || !strings.Contains(said, "用那个数据库自己的备份") {
			t.Errorf("%v：退出码 %d，%s", args, exit, said)
		}
		if strings.Contains(said, "test-only-password") || strings.Contains(said, "192.0.2.1") {
			t.Errorf("%v：说出了连接地址：%s", args, said)
		}
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Errorf("没有备份，却留下了 %s（%v）", target, err)
	}
	if !strings.Contains(helpText, "mysqldump") {
		t.Error("--help 里没有写主库在 MySQL 里时怎么办")
	}
}

// 每个代码的退出码与 --help 里写的一致
func TestExitCodeOf(t *testing.T) {
	want := map[backup.Code]int{
		backup.CodeTargetExists: 3, backup.CodeNoSpace: 3, backup.CodeDatabaseMissing: 3, backup.CodeDatabaseInUse: 3,
		backup.CodeRestoreRunning: 3, backup.CodeBackupNewer: 3, backup.CodeOwnerMismatch: 3, backup.CodeUnsupported: 3,
		backup.CodeBackupInvalid: 4, backup.CodeDatabaseDamaged: 4,
		backup.CodeRestoreHalfDone: 5,
		backup.CodeDiskFull:        1, backup.CodeNotWritable: 1, backup.CodeInterrupted: 1, backup.CodeFailed: 1,
	}
	for code, exit := range want {
		if got := exitCodeOf(code); got != exit {
			t.Errorf("%s：退出码 %d，want %d", code, got, exit)
		}
	}
}

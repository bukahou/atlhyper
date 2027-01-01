package backup

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	_ "AtlHyper/atlhyper_master/store/database/sqlite" // 登记 SQLite
	"AtlHyper/atlhyper_master/store/database/sqlite/sqliteconn"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitetest"
)

// oldDataDir 上一版主控停下之后的数据目录：主库退回上一版的表结构
func oldDataDir(t *testing.T, marker string) string {
	t.Helper()
	path := newDataDir(t, marker)
	sqlitetest.Downgrade(t, path, currentProgram(t).SchemaVersions[RoleMain]-1)
	return path
}

func keeperAt(now string) upgradeKeeper {
	t := realTaker()
	t.inspect = inspectAnyVersion
	return upgradeKeeper{taker: t, now: func() time.Time {
		at, err := time.Parse(time.RFC3339, now)
		if err != nil {
			panic(err)
		}
		return at
	}}
}

func markerIn(t *testing.T, path string) string {
	t.Helper()
	db := openDatabase(t, path)
	defer db.Close()
	var marker string
	if err := db.QueryRow(`SELECT value FROM settings WHERE key = 'test.marker'`).Scan(&marker); err != nil {
		t.Fatal(err)
	}
	return marker
}

func upgradeBackups(t *testing.T, databasePath string) string {
	t.Helper()
	var names []string
	for _, name := range directoryNames(t, filepath.Dir(databasePath)) {
		if strings.HasPrefix(name, beforeUpgradePrefix) {
			names = append(names, name)
		}
	}
	return strings.Join(names, " ")
}

// 已有的库要升级：先在数据目录里留一份完整的备份（还在 -wal 里的也在），名字带升级前的版本，只有自己能读；
// 升级之后用它还原，得到的是升级前的库
func TestKeepBeforeUpgrade_FullCopyThatRestores(t *testing.T) {
	path := oldDataDir(t, "shop")
	old := currentProgram(t).SchemaVersions[RoleMain] - 1
	db := openDatabase(t, path) // 开着：下面这一笔留在 -wal 里
	if _, err := db.Exec(`UPDATE settings SET value = 'only-in-wal' WHERE key = 'test.marker'`); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(path + "-wal"); err != nil || info.Size() == 0 {
		t.Fatalf("这一笔应当还在 -wal 里：%v", err)
	}

	taken, err := keeperAt("2026-12-28T01:02:03Z").keep(context.Background(), path, currentProgram(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("before-upgrade-v%d-20261228T010203Z", old)
	if taken == nil || upgradeBackups(t, path) != name || taken.Dir != filepath.Join(filepath.Dir(path), name) {
		t.Fatalf("留下的是 %q（%+v）", upgradeBackups(t, path), taken)
	}
	for file, want := range map[string]os.FileMode{".": 0o700, "master.db": 0o600, "incident-journal.db": 0o600} {
		if info, err := os.Stat(filepath.Join(taken.Dir, file)); err != nil || info.Mode().Perm() != want {
			t.Errorf("%s 的权限 %v %v，want %o", file, info.Mode().Perm(), err, want)
		}
	}

	upgraded, err := database.NewDatabase(database.Config{Type: "sqlite", Path: path})
	if err != nil {
		t.Fatal(err)
	}
	if err := upgraded.Conn.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Restore(context.Background(), RestoreRequest{DatabasePath: path, BackupDir: taken.Dir, Program: currentProgram(t)}); err != nil {
		t.Fatalf("用它还原: %v", err)
	}
	if got := markerIn(t, path); got != "only-in-wal" {
		t.Errorf("还原出来的是 %q", got)
	}
}

// 不用留的：没有库、刚建的空库、已经是最新的、比程序新的
func TestKeepBeforeUpgrade_NothingToKeep(t *testing.T) {
	empty := filepath.Join(t.TempDir(), "data", "main.db")
	conn, err := sqliteconn.OpenFile(empty)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	older := currentProgram(t)
	older.SchemaVersions = map[Role]int64{RoleMain: 3, RoleJournal: older.SchemaVersions[RoleJournal]}
	for label, c := range map[string]struct {
		path    string
		program Program
	}{
		"没有库":    {filepath.Join(t.TempDir(), "main.db"), currentProgram(t)},
		"刚建的空库":  {empty, currentProgram(t)},
		"已经是最新的": {newDataDir(t, "shop"), currentProgram(t)},
		"比程序新的":  {newDataDir(t, "shop"), older},
	} {
		if taken, err := KeepBeforeUpgrade(context.Background(), c.path, c.program); taken != nil || err != nil {
			t.Errorf("%s：%+v %v", label, taken, err)
		}
		if got := upgradeBackups(t, c.path); got != "" {
			t.Errorf("%s：留下了 %s", label, got)
		}
	}
}

// 隔得久的只留最近两份；升级没成、反复启动时内容没变，不另留、不把更早的挤掉；别的目录不碰
func TestKeepBeforeUpgrade_KeepsTwo(t *testing.T) {
	path := oldDataDir(t, "one")
	old := currentProgram(t).SchemaVersions[RoleMain] - 1
	manual := filepath.Join(filepath.Dir(path), "before-upgrade-v4-manual")
	if err := os.Mkdir(manual, 0o700); err != nil {
		t.Fatal(err)
	}
	keep := func(at string) *Taken {
		t.Helper()
		taken, err := keeperAt(at).keep(context.Background(), path, currentProgram(t))
		if err != nil || taken == nil {
			t.Fatalf("%s：%+v %v", at, taken, err)
		}
		return taken
	}
	names := func(stamps ...string) string {
		out := []string{}
		for _, s := range stamps {
			out = append(out, fmt.Sprintf("before-upgrade-v%d-%s", old, s))
		}
		return strings.Join(append(out, "before-upgrade-v4-manual"), " ")
	}

	first := keep("2026-12-01T00:00:00Z")
	for _, again := range []string{"2026-12-01T00:00:00Z", "2026-12-01T00:00:05Z"} { // 没升成又启动了两次
		if taken := keep(again); taken.Dir != first.Dir {
			t.Errorf("内容没变却另留了 %s", taken.Dir)
		}
	}
	if got := upgradeBackups(t, path); got != names("20261201T000000Z") {
		t.Fatalf("留着 %s", got)
	}
	for i, at := range []string{"2026-12-05T00:00:00Z", "2026-12-09T00:00:00Z"} {
		writeMarker(t, path, fmt.Sprintf("later-%d", i))
		keep(at)
	}
	if got := upgradeBackups(t, path); got != names("20261205T000000Z", "20261209T000000Z") {
		t.Errorf("留着 %s", got)
	}
}

// 7 天之内的都留着，不管几份：一天里连着升几次，退得回最早那一版；过了 7 天的才删，至少留两份
func TestKeepBeforeUpgrade_KeepsAWeek(t *testing.T) {
	path := oldDataDir(t, "one")
	stamps := func() (out []string) {
		kept, err := keptBeforeUpgrade(filepath.Dir(path))
		if err != nil {
			t.Fatal(err)
		}
		for _, name := range kept {
			_, stamp, _ := strings.Cut(strings.TrimPrefix(name, beforeUpgradePrefix), "-")
			out = append(out, stamp)
		}
		return out
	}
	for _, step := range []struct {
		at   string
		want []string
	}{
		{"2026-12-28T02:00:00Z", []string{"20261228T020000Z"}},
		{"2026-12-28T04:00:00Z", []string{"20261228T020000Z", "20261228T040000Z"}},
		{"2026-12-29T01:00:00Z", []string{"20261228T020000Z", "20261228T040000Z", "20261229T010000Z"}},
		{"2027-01-04T03:00:00Z", []string{"20261228T040000Z", "20261229T010000Z", "20270104T030000Z"}},
		{"2027-06-01T00:00:00Z", []string{"20270104T030000Z", "20270601T000000Z"}},
	} {
		writeMarker(t, path, step.at)
		if _, err := keeperAt(step.at).keep(context.Background(), path, currentProgram(t)); err != nil {
			t.Fatal(err)
		}
		if got := stamps(); !slices.Equal(got, step.want) {
			t.Errorf("%s 之后留着 %v，应为 %v", step.at, got, step.want)
		}
	}
}

// 放不下时先删最早的自动备份腾地方，够了就停，最近的一份一定留着；全删掉（除了最近一份）也不够时一份都不动，照样拒绝
func TestKeepBeforeUpgrade_MakesRoom(t *testing.T) {
	path := oldDataDir(t, "one")
	dir := filepath.Dir(path)
	keep := func(at string, volume int64) error {
		t.Helper()
		writeMarker(t, path, at)
		k := keeperAt(at)
		k.taker.freeBytes = func(string) (int64, error) { return volume - directorySize(t, dir), nil }
		_, err := k.keep(context.Background(), path, currentProgram(t))
		return err
	}
	const roomy = int64(1) << 40
	for _, at := range []string{"2026-12-01T00:00:00Z", "2026-12-02T00:00:00Z", "2026-12-03T00:00:00Z"} {
		if err := keep(at, roomy); err != nil {
			t.Fatal(err)
		}
	}
	before := upgradeBackups(t, path)
	kept, _ := keptBeforeUpgrade(dir)
	one := directorySize(t, filepath.Join(dir, kept[0]))
	used := directorySize(t, dir)
	need := func() int64 { // 现在再留一份要多少
		_, size, err := realTaker().sourceDatabases(context.Background(), dataFilesOf(path))
		if err != nil {
			t.Fatal(err)
		}
		return size + spaceReserve
	}()

	err := keep("2026-12-04T00:00:00Z", used+need-3*one)
	requireProblem(t, "两份都删也不够", err, CodeNoSpace, "")
	if got := upgradeBackups(t, path); got != before {
		t.Errorf("删了也不够时一份都不该动，留着 %s，原来 %s", got, before)
	}
	if err := keep("2026-12-04T00:00:00Z", used+need-one/2); err != nil {
		t.Fatalf("删一份就够：%v", err)
	}
	if got := upgradeBackups(t, path); strings.Contains(got, "20261201T") || !strings.Contains(got, "20261202T") || !strings.Contains(got, "20261203T") || !strings.Contains(got, "20261204T") {
		t.Errorf("应当只删最早的一份，留着 %s", got)
	}
}

func directorySize(t *testing.T, dir string) int64 {
	t.Helper()
	total, err := directoryBytes(dir)
	if err != nil {
		t.Fatal(err)
	}
	return total
}

// 盘不够：什么都不留、返回错误并写清要多少、还剩多少；原来的几份还在
func TestKeepBeforeUpgrade_NoSpace(t *testing.T) {
	path := oldDataDir(t, "one")
	if _, err := keeperAt("2026-12-01T00:00:00Z").keep(context.Background(), path, currentProgram(t)); err != nil {
		t.Fatal(err)
	}
	writeMarker(t, path, "two")
	kept := upgradeBackups(t, path)
	full := keeperAt("2026-12-02T00:00:00Z")
	full.taker.freeBytes = func(string) (int64, error) { return 5 << 20, nil }
	taken, err := full.keep(context.Background(), path, currentProgram(t))
	if taken != nil {
		t.Errorf("不该留下 %+v", taken)
	}
	requireProblem(t, "盘不够", err, CodeNoSpace, "")
	if !strings.Contains(err.Error(), "要 1") || !strings.Contains(err.Error(), "只剩 5.0 MiB") {
		t.Errorf("应写清要多少、还剩多少：%v", err)
	}
	if got := upgradeBackups(t, path); got != kept {
		t.Errorf("留着 %s，want %s", got, kept)
	}
}

// 记版本之前的旧库（有表、没有版本表）也留得下
func TestKeepBeforeUpgrade_UnversionedDatabase(t *testing.T) {
	path := newDataDir(t, "ancient")
	db := openDatabase(t, path)
	if _, err := db.Exec(`DROP TABLE goose_db_version`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	taken, err := keeperAt("2026-12-01T00:00:00Z").keep(context.Background(), path, currentProgram(t))
	if err != nil || taken == nil || filepath.Base(taken.Dir) != "before-upgrade-v0-20261201T000000Z" {
		t.Fatalf("%+v %v", taken, err)
	}
	if got := markerIn(t, filepath.Join(taken.Dir, "master.db")); got != "ancient" {
		t.Errorf("副本里是 %q", got)
	}
}

// 复发日志库坏了不挡升级（主控没有它也照常启动）：只备份主库。主库坏了则留不成，不升级
func TestKeepBeforeUpgrade_DamagedDatabases(t *testing.T) {
	path := oldDataDir(t, "shop")
	journal := filepath.Join(filepath.Dir(path), "incident-journal.db")
	if err := os.WriteFile(journal, []byte("这不是一个库，这不是一个库，这不是一个库，这不是一个库，这不是一个库"), 0o600); err != nil {
		t.Fatal(err)
	}
	taken, err := keeperAt("2026-12-01T00:00:00Z").keep(context.Background(), path, currentProgram(t))
	if err != nil || taken == nil || len(taken.Manifest.Files) != 1 || taken.Manifest.Files[0].Role != RoleMain {
		t.Fatalf("复发日志库坏了：%+v %v", taken, err)
	}

	if err := os.Remove(journal); err != nil {
		t.Fatal(err)
	}
	damageMiddle(t, path)
	taken, err = keeperAt("2026-12-02T00:00:00Z").keep(context.Background(), path, currentProgram(t))
	requireProblem(t, "主库坏了", err, CodeDatabaseDamaged, "")
	if taken != nil || strings.Contains(upgradeBackups(t, path), "20261202") {
		t.Errorf("坏的库不该留成备份：%+v，%s", taken, upgradeBackups(t, path))
	}
}

// damageMiddle 把库文件中间的一段清零
func damageMiddle(t *testing.T, path string) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	clear(content[len(content)/4 : len(content)/2])
	if err := os.WriteFile(path, content, 0o600); err != nil {
		t.Fatal(err)
	}
}

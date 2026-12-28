package backup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master_v2/database/sqlite/sqlitefile"
)

const (
	// beforeUpgradePrefix 升级前自动做的备份放在数据目录里：before-upgrade-v<升级前的表结构版本>-<时刻>
	beforeUpgradePrefix = "before-upgrade-v"
	// beforeUpgradeKept 只留最近几份
	beforeUpgradeKept = 2
)

// beforeUpgradeName 自动做的备份的目录名；时刻一节照字母排就是先后
var beforeUpgradeName = regexp.MustCompile(`^` + beforeUpgradePrefix + `\d+-(\d{8}T\d{6}Z(?:-\d+)?)$`)

// KeepBeforeUpgrade 已有的库要升级表结构时，先在数据目录里做一份备份（与 Take 做的一样，restore 命令认得）。
// 空库、已经是最新的、比程序新的都不做，返回 nil。返回错误时⛔ 不要接着升级：升级之后旧版本打不开这个库，没有备份就退不回去。
//
// 与最近一份的内容完全一样时不另留（升级没成、反复重启时，不把更早的那份挤掉）
func KeepBeforeUpgrade(ctx context.Context, databasePath string, program Program) (*Taken, error) {
	t := realTaker()
	t.inspect = inspectAnyVersion
	return upgradeKeeper{taker: t, now: time.Now}.keep(ctx, databasePath, program)
}

type upgradeKeeper struct {
	taker taker
	now   func() time.Time
}

func (k upgradeKeeper) keep(ctx context.Context, databasePath string, program Program) (*Taken, error) {
	databasePath, err := filepath.Abs(databasePath)
	if err != nil {
		return nil, failure("解析路径", err)
	}
	data := dataFilesOf(databasePath)
	version, needed, err := pendingUpgrade(ctx, data, program)
	if err != nil || !needed {
		return nil, err
	}
	kept, err := keptBeforeUpgrade(data.dir)
	if err != nil {
		return nil, failure("看以前留的备份", err)
	}
	target, err := unusedName(filepath.Join(data.dir, fmt.Sprintf("%s%d-%s", beforeUpgradePrefix, version, k.now().UTC().Format(previousStamp))))
	if err != nil {
		return nil, failure("定备份的名字", err)
	}
	taken, err := k.take(ctx, TakeRequest{DatabasePath: databasePath, TargetDir: target, Program: program})
	if err != nil {
		return nil, err
	}
	if len(kept) > 0 {
		newest := filepath.Join(data.dir, kept[len(kept)-1])
		if last, err := readManifest(newest); err == nil && sameFiles(last, taken.Manifest) {
			if err := os.RemoveAll(taken.Dir); err != nil {
				log.Warn("与上一份相同的备份没删掉，可以手动删", "dir", taken.Dir, "err", err)
			}
			return &Taken{Dir: newest, Manifest: last, Warnings: taken.Warnings}, nil
		}
	}
	// 新的一份做好了才删旧的
	for len(kept) >= beforeUpgradeKept {
		if err := os.RemoveAll(filepath.Join(data.dir, kept[0])); err != nil {
			log.Warn("更早的升级前备份没删掉，可以手动删", "dir", kept[0], "err", err)
		}
		kept = kept[1:]
	}
	return &taken, nil
}

// pendingUpgrade 主库现在是第几版、要不要升级。只看主库：复发日志库里只有还没写进主库的复发，坏了主控也照常启动
func pendingUpgrade(ctx context.Context, data dataFiles, program Program) (version int64, needed bool, err error) {
	path := data.path(RoleMain)
	found, err := exists(path)
	if err != nil {
		return 0, false, failure("找库文件", err)
	}
	if !found {
		return 0, false, nil // 新装：没有要留的
	}
	version, empty, err := sqlitefile.LiveSchemaVersion(ctx, path)
	if err != nil {
		return 0, false, failure("读表结构版本", err)
	}
	return version, !empty && version < program.SchemaVersions[RoleMain], nil
}

// take 两个库一起备份；复发日志库坏了时只备份主库
func (k upgradeKeeper) take(ctx context.Context, req TakeRequest) (Taken, error) {
	taken, err := k.taker.take(ctx, req)
	var problem *Problem
	if !errors.As(err, &problem) || problem.Code != CodeDatabaseDamaged {
		return taken, err
	}
	mainOnly := k.taker
	mainOnly.roles = []Role{RoleMain}
	taken, mainErr := mainOnly.take(ctx, req)
	if mainErr != nil {
		return Taken{}, mainErr
	}
	log.Warn("复发日志库坏了，升级前只备份了主库", "dir", taken.Dir, "err", err)
	return taken, nil
}

// inspectAnyVersion 同 InspectStandalone，记版本之前的旧库也收下（算第 0 版）
func inspectAnyVersion(ctx context.Context, path string) (int64, error) {
	version, err := sqlitefile.InspectStandalone(ctx, path)
	if errors.Is(err, sqlitefile.ErrUnversioned) {
		return 0, nil
	}
	return version, err
}

// keptBeforeUpgrade 数据目录里自动做的那几份，旧的在前
func keptBeforeUpgrade(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() && beforeUpgradeName.MatchString(entry.Name()) {
			names = append(names, entry.Name())
		}
	}
	at := func(name string) string { return beforeUpgradeName.FindStringSubmatch(name)[1] }
	slices.SortStableFunc(names, func(a, b string) int { return strings.Compare(at(a), at(b)) })
	return names, nil
}

// unusedName base 已经有了就加 -2、-3（同一秒里又启动了一次）
func unusedName(base string) (string, error) {
	name := base
	for n := 2; ; n++ {
		taken, err := exists(name)
		if err != nil || !taken {
			return name, err
		}
		name = fmt.Sprintf("%s-%d", base, n)
	}
}

// sameFiles 两份备份里的库逐字节相同
func sameFiles(a, b Manifest) bool { return slices.Equal(a.Files, b.Files) }

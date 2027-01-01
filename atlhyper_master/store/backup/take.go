package backup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitefile"
)

// TakeRequest 做一份备份
type TakeRequest struct {
	DatabasePath string // 主库；复发日志库在它旁边
	TargetDir    string // 备份放在这个目录，须还不存在；上级目录没有时会建
	Program      Program
}

// Taken 做好的备份
type Taken struct {
	Dir      string   `json:"dir"`
	Manifest Manifest `json:"manifest"`
	// Warnings 备份是好的，但有要注意的
	Warnings []string `json:"warnings"`
}

// Take 做一份备份。主控可以正开着：两个库的内容是同一时刻的，写到一半的事务不会进来。
// 先写在目标旁边的临时目录里，核对完好之后才改成目标的名字；没做成时不留下任何东西。
// 出错时返回 *Problem
func Take(ctx context.Context, req TakeRequest) (Taken, error) {
	return realTaker().take(ctx, req)
}

func realTaker() taker {
	return taker{roles: roles, freeBytes: freeBytes, copyDatabases: sqlitefile.CopyAtSameInstant, inspect: sqlitefile.InspectStandalone}
}

type taker struct {
	roles         []Role // 备份哪几个库，主库在前
	freeBytes     func(dir string) (int64, error)
	copyDatabases func(ctx context.Context, main sqlitefile.CopyPlan, beside ...sqlitefile.CopyPlan) (time.Time, error)
	// inspect 核对复制好的一份完不完好，读出表结构版本
	inspect func(ctx context.Context, path string) (schemaVersion int64, err error)
}

func (t taker) take(ctx context.Context, req TakeRequest) (Taken, error) {
	databasePath, target, err := absolutePaths(req.DatabasePath, req.TargetDir)
	if err != nil {
		return Taken{}, failure("解析路径", err)
	}
	if err := refuseExisting(target); err != nil {
		return Taken{}, err
	}
	present, size, err := t.sourceDatabases(ctx, dataFilesOf(databasePath))
	if err != nil {
		return Taken{}, err
	}

	parent := filepath.Dir(target)
	if err := os.MkdirAll(parent, privateDir); err != nil {
		return Taken{}, failure("建目录 "+parent, err)
	}
	removeAbandoned(parent, backupWorkPrefix)
	if err := t.ensureSpace(parent, size); err != nil {
		return Taken{}, err
	}
	work, err := createWorkDir(parent, backupWorkPrefix)
	if err != nil {
		return Taken{}, failure("在 "+parent+" 里建目录", err)
	}
	finished := false
	defer func() {
		if finished {
			if releaseErr := work.release(); releaseErr != nil {
				log.Warn("备份已经做好，目录锁没放开", "dir", target, "err", releaseErr)
			}
			return
		}
		if discardErr := work.discard(); discardErr != nil {
			log.Warn("写到一半的目录没删掉，可以手动删", "dir", work.path, "err", discardErr)
		}
	}()

	manifest, err := t.fill(ctx, work.path, dataFilesOf(databasePath), present, req.Program)
	if err != nil {
		return Taken{}, err
	}
	if err := refuseExisting(target); err != nil {
		return Taken{}, err
	}
	// 写的这段时间里别人在目标处建了同名的非空目录时，改名会失败，不会盖掉它
	if err := os.Rename(work.path, target); err != nil {
		return Taken{}, failure("把写好的备份改名为 "+target, err)
	}
	work.path = target // 之后出错时要删的是改名后的目录
	if err := syncPath(parent); err != nil {
		return Taken{}, failure("让 "+target+" 落盘", err)
	}
	finished = true
	return Taken{Dir: target, Manifest: manifest, Warnings: storageWarnings(database.DirectoryStorage(parent))}, nil
}

// fill 在 dir 里写好一份完整的备份并落盘
func (t taker) fill(ctx context.Context, dir string, source dataFiles, present []Role, program Program) (Manifest, error) {
	plans := make([]sqlitefile.CopyPlan, 0, len(present))
	for _, role := range present {
		plans = append(plans, sqlitefile.CopyPlan{Source: source.path(role), Target: filepath.Join(dir, backupFileName(role))})
	}
	takenAt, err := t.copyDatabases(ctx, plans[0], plans[1:]...)
	if err != nil {
		return Manifest{}, failure("复制库", err)
	}
	files := make([]ManifestFile, 0, len(present))
	for i, role := range present {
		file, err := t.describeCopy(ctx, role, plans[i])
		if err != nil {
			return Manifest{}, err
		}
		files = append(files, file)
	}
	manifest := newManifest(takenAt, program, files)
	if err := manifest.write(dir); err != nil {
		return Manifest{}, failure("写 "+ManifestName, err)
	}
	if err := syncPath(dir); err != nil {
		return Manifest{}, failure("让备份落盘", err)
	}
	return manifest, nil
}

// describeCopy 核对刚复制的一份、让它落盘，算出说明里的那一行。
// 副本与源库逐页相同：副本坏了就是源库坏了
func (t taker) describeCopy(ctx context.Context, role Role, plan sqlitefile.CopyPlan) (ManifestFile, error) {
	version, err := t.inspect(ctx, plan.Target)
	if err != nil {
		return ManifestFile{}, failure("核对复制好的库", err)
	}
	if err := syncPath(plan.Target); err != nil {
		return ManifestFile{}, failure("让备份落盘", err)
	}
	size, sum, err := digestFile(ctx, plan.Target)
	if err != nil {
		return ManifestFile{}, failure("算校验和", err)
	}
	return ManifestFile{Role: role, Name: filepath.Base(plan.Target), SizeBytes: size, SHA256: sum, SchemaVersion: version}, nil
}

func (t taker) ensureSpace(dir string, size int64) error {
	free, err := t.freeBytes(dir)
	if err != nil {
		return failure("看剩余空间", err)
	}
	return requireSpace(dir, free, size)
}

// requireSpace 放不下就不动手
func requireSpace(dir string, free, size int64) error {
	need := size + spaceReserve
	if free >= need {
		return nil
	}
	return refuse(CodeNoSpace, fmt.Sprintf("空间不够：要 %s（数据 %s，另留 %s 余量），%s 只剩 %s",
		FormatBytes(need), FormatBytes(size), FormatBytes(spaceReserve), dir, FormatBytes(free)))
}

// sourceDatabases 要备份哪几个库（主库在前）、合计多大。没有复发日志库不算错：主控下次启动会建
func (t taker) sourceDatabases(ctx context.Context, source dataFiles) ([]Role, int64, error) {
	var present []Role
	var total int64
	for _, role := range t.roles {
		found, err := exists(source.path(role))
		if err != nil {
			return nil, 0, failure("找库文件", err)
		}
		if !found && role == RoleMain {
			return nil, 0, refuse(CodeDatabaseMissing, fmt.Sprintf("%s 没有主控的库；库在别处时用 MASTER_DB_PATH 指过去", source.path(role)))
		}
		if !found {
			continue
		}
		size, err := sqlitefile.SizeBytes(ctx, source.path(role))
		if err != nil {
			return nil, 0, failure("读库的大小", err)
		}
		present = append(present, role)
		total += size
	}
	return present, total, nil
}

// storageWarnings 备份放的地方留不留得住
func storageWarnings(kind database.StorageKind) []string {
	switch kind {
	case database.StorageContainerLayer:
		return []string{"备份在容器自己的文件层上，换容器后就没了：拷到别处，或放进挂了卷的目录"}
	case database.StorageMemory:
		return []string{"备份在内存文件系统（tmpfs）上，重启后就没了：拷到别处，或放进挂了卷的目录"}
	}
	return []string{}
}

func refuseExisting(target string) error {
	_, err := os.Lstat(target)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case err != nil:
		return failure("看目标目录", err)
	}
	return refuse(CodeTargetExists, target+" 已经有了，不覆盖：换一个名字")
}

func absolutePaths(first, second string) (string, string, error) {
	a, err := filepath.Abs(first)
	if err != nil {
		return "", "", err
	}
	b, err := filepath.Abs(second)
	return a, b, err
}

// FormatBytes 给人看的大小
func FormatBytes(n int64) string {
	const kib = 1 << 10
	switch {
	case n >= kib*kib*kib:
		return fmt.Sprintf("%.1f GiB", float64(n)/(kib*kib*kib))
	case n >= kib*kib:
		return fmt.Sprintf("%.1f MiB", float64(n)/(kib*kib))
	default:
		return fmt.Sprintf("%.1f KiB", float64(n)/kib)
	}
}

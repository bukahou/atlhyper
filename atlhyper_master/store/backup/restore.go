package backup

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"AtlHyper/atlhyper_master/store/database/sqlite/sqliteconn"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqlitefile"
)

// RestoreRequest 用一份备份换掉主控的库
type RestoreRequest struct {
	DatabasePath string // 主库；复发日志库在它旁边
	BackupDir    string
	Program      Program
}

// Restored 还原的结果
type Restored struct {
	DatabasePath string   `json:"databasePath"`
	BackupDir    string   `json:"backupDir"`
	Manifest     Manifest `json:"manifest"`
	// PreviousDir 原来的库挪到了这里；原来没有库时为空
	PreviousDir string `json:"previousDir"`
	// UndidUnfinished 上次有一次还原换到一半，这次先把它退回去了
	UndidUnfinished bool `json:"undidUnfinished"`
	// UnfinishedPlans 备份里批准了、还没结束的方案有几份（见 unfinishedPlans）
	UnfinishedPlans int `json:"unfinishedPlans"`
}

// Restore 用备份换掉主控的库。主控须停着；原来的库挪进数据目录里的 before-restore-<时刻>，不删。
//
// 先核对备份、把它复制到数据目录里再核对，之后才动原来的库；换库只是几次改名，任何一步失败都退回原样。
// 出错时返回 *Problem，Data 写明数据目录现在的样子
func Restore(ctx context.Context, req RestoreRequest) (Restored, error) {
	return restorer{now: time.Now, freeBytes: freeBytes, heldByOther: sqlitefile.HeldByOther, rename: os.Rename}.restore(ctx, req)
}

type restorer struct {
	now         func() time.Time
	freeBytes   func(dir string) (int64, error)
	heldByOther func(path string) (sqlitefile.Holder, error)
	rename      func(oldPath, newPath string) error
}

func (r restorer) restore(ctx context.Context, req RestoreRequest) (Restored, error) {
	restored, err := r.run(ctx, req)
	if err == nil {
		return restored, nil
	}
	problem := failure("还原", err)
	if problem.Data == "" {
		problem.Data = DataUnchanged
	}
	return Restored{}, problem
}

func (r restorer) run(ctx context.Context, req RestoreRequest) (Restored, error) {
	databasePath, backupDir, err := absolutePaths(req.DatabasePath, req.BackupDir)
	if err != nil {
		return Restored{}, failure("解析路径", err)
	}
	verified, err := Verify(ctx, backupDir, req.Program)
	if err != nil {
		return Restored{}, err
	}
	if verified.Newer != "" {
		return Restored{}, refuse(CodeBackupNewer, verified.Newer+"：用做这份备份的版本（"+verified.Manifest.ProgramVersion+"）或更新的来还原")
	}

	data := dataFilesOf(databasePath)
	if err := os.MkdirAll(data.dir, privateDir); err != nil {
		return Restored{}, failure("建数据目录", err)
	}
	unlock, err := lockDataDir(data.dir)
	if err != nil {
		return Restored{}, err
	}
	defer unlock()
	if err := r.requireStopped(data); err != nil {
		return Restored{}, err
	}
	undid, err := r.undoUnfinished(data)
	if err != nil {
		return Restored{}, err
	}

	staged, err := r.stage(ctx, data, backupDir, verified.Manifest)
	if err != nil {
		return Restored{}, err
	}
	defer func() {
		if err := staged.discard(); err != nil {
			log.Warn("还原用的临时目录没删掉，可以手动删", "dir", staged.path, "err", err)
		}
	}()
	previous, err := r.replace(ctx, data, staged.path, backupDir, verified.Manifest)
	if err != nil {
		return Restored{}, err
	}
	plans, err := unfinishedPlans(ctx, backupDir)
	if err != nil { // 库已经换好，只是少一句提示
		log.Warn("没能数出备份里有几份没做完的方案", "dir", backupDir, "err", err)
	}
	return Restored{DatabasePath: databasePath, BackupDir: backupDir, Manifest: verified.Manifest,
		PreviousDir: previous, UndidUnfinished: undid, UnfinishedPlans: plans}, nil
}

// lockDataDir 同一个数据目录上同时只做一个还原
func lockDataDir(dir string) (unlock func(), err error) {
	f, err := os.Open(dir)
	if err != nil {
		return nil, failure("打开数据目录", err)
	}
	unlock = func() { _ = f.Close() } // 只读打开的目录，关闭没有要落盘的
	locked, err := tryLockDir(f)
	if err != nil {
		log.Warn("目录锁不可用：不要同时跑两个还原", "dir", dir, "err", err)
		return unlock, nil
	}
	if !locked {
		unlock()
		return nil, refuse(CodeRestoreRunning, "另一个还原正在这个数据目录上做")
	}
	return unlock, nil
}

// requireStopped 有别的进程开着库就不动手
func (r restorer) requireStopped(data dataFiles) error {
	for _, role := range roles {
		holder, err := r.heldByOther(data.path(role))
		if errors.Is(err, errors.ErrUnsupported) {
			return refuse(CodeUnsupported, "这个平台上判断不了主控开没开着，不做还原")
		}
		if err != nil {
			return failure("看主控开没开着", err)
		}
		if !holder.Held {
			continue
		}
		who := "有别的进程"
		if holder.PID > 0 {
			who = fmt.Sprintf("进程 %d ", holder.PID)
		}
		return refuse(CodeDatabaseInUse, who+"开着 "+data.path(role)+"：先停掉主控（在 Kubernetes 里把副本数改成 0），再还原")
	}
	return nil
}

// undoUnfinished 上次换到一半的先退回去，再从头还原
func (r restorer) undoUnfinished(data dataFiles) (bool, error) {
	name, err := UnfinishedRestore(filepath.Join(data.dir, data.main))
	if err != nil {
		return false, failure("看有没有换到一半的还原", err)
	}
	if name == "" {
		return false, nil
	}
	s, err := resumeSwitchover(data, name, r.rename)
	if err == nil {
		err = s.undo()
	}
	if err != nil {
		return false, halfDone(filepath.Join(data.dir, name), err)
	}
	return true, nil
}

// stage 把备份复制进数据目录里的临时目录，核对复制得一字不差，属主改成和原来的库一样
func (r restorer) stage(ctx context.Context, data dataFiles, backupDir string, manifest Manifest) (*workDir, error) {
	removeAbandoned(data.dir, restoreWorkPrefix)
	free, err := r.freeBytes(data.dir)
	if err != nil {
		return nil, failure("看剩余空间", err)
	}
	if err := requireSpace(data.dir, free, manifest.TotalBytes()); err != nil {
		return nil, err
	}
	work, err := createWorkDir(data.dir, restoreWorkPrefix)
	if err != nil {
		return nil, failure("在数据目录里建目录", err)
	}
	if err := stageFiles(ctx, data, work.path, backupDir, manifest); err != nil {
		if discardErr := work.discard(); discardErr != nil {
			log.Warn("还原用的临时目录没删掉，可以手动删", "dir", work.path, "err", discardErr)
		}
		return nil, err
	}
	return work, nil
}

func stageFiles(ctx context.Context, data dataFiles, dir, backupDir string, manifest Manifest) error {
	for _, file := range manifest.Files {
		target := filepath.Join(dir, file.Name)
		size, sum, err := copyFileSynced(ctx, filepath.Join(backupDir, file.Name), target)
		if err != nil {
			return failure("把备份复制进数据目录", err)
		}
		if size != file.SizeBytes || sum != file.SHA256 {
			return invalid(filepath.Join(backupDir, file.Name)+" 在还原期间变了", nil)
		}
		if err := matchOwner(data.path(RoleMain), target); err != nil {
			return err
		}
	}
	if err := syncPath(dir); err != nil {
		return failure("让复制进来的备份落盘", err)
	}
	return nil
}

// matchOwner 还原的文件只有属主能读（0600）：属主要和原来的库一样，否则主控起来后读不了自己的库
func matchOwner(current, target string) error {
	now, err := os.Stat(current)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return failure("看原来的库属于谁", err)
	}
	created, err := os.Stat(target)
	if err != nil {
		return failure("看还原的文件属于谁", err)
	}
	uid, gid, ok := sqliteconn.FileOwner(now)
	newUID, newGID, newOK := sqliteconn.FileOwner(created)
	if !ok || !newOK || uid == newUID && gid == newGID {
		return nil
	}
	if err := os.Chown(target, uid, gid); err != nil {
		if uid == newUID { // 只差用户组：属主读得了，不影响主控
			return nil
		}
		return &Problem{Code: CodeOwnerMismatch, Err: err,
			Message: fmt.Sprintf("原来的库属于用户 %d，现在是用户 %d 在还原，还原后主控会读不了：用跑主控的那个用户来还原", uid, newUID)}
	}
	return nil
}

// replace 换库；失败时退回原样。返回原来的库挪到了哪（原来没有时为空）。
// 从这里开始不理会停止信号：只剩几次改名和一次核对，停在中间比做完更糟
func (r restorer) replace(ctx context.Context, data dataFiles, staged, backupDir string, manifest Manifest) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", failure("还原", err)
	}
	ctx = context.WithoutCancel(ctx)
	record := switchRecord{BackupDir: backupDir, BackupTakenAt: manifest.TakenAt}
	s, err := beginSwitchover(data, record, r.now(), r.rename)
	if err != nil {
		return "", failure("准备换库", err)
	}
	// 标记放好之后再看一次：之后才启动的主控看到标记会拒绝启动，之前启动的在这里认得出
	err = r.requireStopped(data)
	if err == nil {
		err = s.run(staged, manifest.Files, func() error {
			for _, file := range manifest.Files {
				if err := verifyFile(ctx, data.path(file.Role), file); err != nil {
					return err
				}
			}
			return nil
		})
	}
	if err != nil {
		if undoErr := s.undo(); undoErr != nil {
			return "", halfDone(s.unfinished(), errors.Join(err, undoErr))
		}
		return "", err
	}
	return s.finish()
}

// finish 换好之后的收尾：让改名落盘；原来没有库时不留空目录
func (s *switchover) finish() (string, error) {
	previous := s.previous
	var err error
	if len(s.record.Files) == 0 {
		previous, err = "", os.RemoveAll(s.previous)
	}
	if err = errors.Join(err, syncPath(s.data.dir)); err != nil {
		problem := failure("已经换好并核对过，收尾", err)
		problem.Data = DataRestored
		return "", problem
	}
	return previous, nil
}

func halfDone(unfinished string, err error) *Problem {
	return &Problem{Code: CodeRestoreHalfDone, Data: DataUnfinished, Err: err,
		Message: "换库换到一半，又没能退回去。原来的库在 " + unfinished + "，⛔ 不要删；排除下面的问题后再跑一次 restore，会先退回去再重新还原"}
}

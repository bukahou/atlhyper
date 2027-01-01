package backup

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// 写到一半的目录的名字前缀：只有本包用，看名字就知道没写完，进程不在了就可以清掉
const (
	backupWorkPrefix  = ".atlhyper-backup-partial-"
	restoreWorkPrefix = ".atlhyper-restore-partial-"
)

// createAttempts 刚建好、还没锁上时可能被另一个进程当成没人要的清掉，再建一个
const createAttempts = 5

// workDir 写到一半的目录。写它的进程一直锁着它：进程被强行杀掉时锁随之放开，下一次据此认出并清掉
type workDir struct {
	path string
	lock *os.File
}

func createWorkDir(parent, prefix string) (*workDir, error) {
	for range createAttempts {
		path, err := os.MkdirTemp(parent, prefix) // 权限 0700
		if err != nil {
			return nil, err
		}
		lock, err := os.Open(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, errors.Join(err, os.Remove(path))
		}
		locked, err := tryLockDir(lock)
		if err != nil {
			// 有的文件系统不支持目录锁：照常写，只是被强行杀掉时留下的要人清
			log.Warn("目录锁不可用，这次若被强行杀掉，写到一半的目录要手动删", "dir", path, "err", err)
			return &workDir{path: path, lock: lock}, nil
		}
		if locked && stillThere(path, lock) {
			return &workDir{path: path, lock: lock}, nil
		}
		_ = lock.Close() // 只读打开的目录，关闭没有要落盘的
	}
	return nil, fmt.Errorf("在 %s 建临时目录 %d 次都被清掉了", parent, createAttempts)
}

// stillThere path 还是锁着的那个目录（没有在加锁之前被删掉）
func stillThere(path string, lock *os.File) bool {
	onDisk, err := os.Lstat(path)
	if err != nil {
		return false
	}
	held, err := lock.Stat()
	return err == nil && os.SameFile(onDisk, held)
}

// release 放开锁；目录留着（已经改成了正式的名字）
func (w *workDir) release() error { return w.lock.Close() }

// discard 删掉整个目录，再放开锁
func (w *workDir) discard() error {
	return errors.Join(os.RemoveAll(w.path), w.lock.Close())
}

// removeAbandoned 清掉 parent 里被强行杀掉的进程留下的、写到一半的目录；还有进程在写的不动
func removeAbandoned(parent, prefix string) {
	entries, err := os.ReadDir(parent)
	if err != nil {
		log.Warn("没能查看有没有上次留下的、写到一半的目录", "dir", parent, "err", err)
		return
	}
	for _, entry := range entries {
		if !entry.IsDir() || !strings.HasPrefix(entry.Name(), prefix) {
			continue
		}
		if err := removeIfUnlocked(filepath.Join(parent, entry.Name())); err != nil {
			log.Warn("上次留下的、写到一半的目录没清掉", "dir", entry.Name(), "err", err)
		}
	}
}

func removeIfUnlocked(path string) error {
	lock, err := os.Open(path)
	if err != nil {
		return err
	}
	defer lock.Close()
	locked, err := tryLockDir(lock)
	if err != nil || !locked {
		return err
	}
	return os.RemoveAll(path)
}

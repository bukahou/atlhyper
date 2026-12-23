//go:build linux || darwin

package backup

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// tryLockDir 给目录加独占锁，不等；别的进程锁着时返回 false。锁随 f 关闭或进程结束放开
func tryLockDir(f *os.File) (bool, error) {
	err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return false, nil
	}
	return err == nil, err
}

// freeBytes 当前用户在这个目录里还能写多少
func freeBytes(dir string) (int64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, &os.PathError{Op: "statfs", Path: dir, Err: err}
	}
	return int64(st.Bavail) * int64(st.Bsize), nil //nolint:unconvert // 各平台上两个字段的整数类型不同
}

// ownerOf 文件属于谁
func ownerOf(info fs.FileInfo) (uid, gid int, ok bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, false
	}
	return int(st.Uid), int(st.Gid), true
}

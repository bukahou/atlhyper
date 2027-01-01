//go:build linux || darwin

package sqliteconn

import (
	"io/fs"
	"syscall"
)

// FileOwner 文件属于谁
func FileOwner(info fs.FileInfo) (uid, gid int, ok bool) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, 0, false
	}
	return int(st.Uid), int(st.Gid), true
}

// accessWrite access(2) 的 W_OK
const accessWrite = 2

// writableByUs 当前用户写不写得进这个文件或目录
func writableByUs(path string) bool { return syscall.Access(path, accessWrite) == nil }

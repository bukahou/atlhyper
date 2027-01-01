//go:build linux || darwin

package sqlitefile

import (
	"errors"
	"io/fs"
	"os"
	"syscall"
)

// SQLite 文件锁所在的字节段（文件格式的一部分，见 sqlite.org/fileformat2.html 的 Lock-Byte Page）
const (
	lockPageOffset = 1 << 30
	lockPageLength = 512
)

// Holder 开着一个库的别的进程
type Holder struct {
	Held bool
	PID  int // 进程号；在别的容器里、看不到时为 0
}

// HeldByOther 有没有别的进程开着 path 这个库。
//
// WAL 模式的连接从打开到关闭一直持有文件上的共享锁，所以问系统「现在能不能独占」就知道有没有人开着：
// 只问不占，不碰文件内容，库坏了也问得出。看不到本进程自己开的；没有这个文件时 Held 为 false。
// ⛔ 本进程正用 SQLite 开着 path 时不要调用：关掉这里打开的文件会连带放掉本进程在它上面的锁
func HeldByOther(path string) (Holder, error) {
	f, err := os.Open(path)
	if errors.Is(err, fs.ErrNotExist) {
		return Holder{}, nil
	}
	if err != nil {
		return Holder{}, err
	}
	defer f.Close()
	probe := syscall.Flock_t{Type: syscall.F_WRLCK, Start: lockPageOffset, Len: lockPageLength}
	if err := syscall.FcntlFlock(f.Fd(), syscall.F_GETLK, &probe); err != nil {
		return Holder{}, &os.PathError{Op: "fcntl", Path: path, Err: err}
	}
	if probe.Type == syscall.F_UNLCK {
		return Holder{}, nil
	}
	return Holder{Held: true, PID: max(int(probe.Pid), 0)}, nil
}

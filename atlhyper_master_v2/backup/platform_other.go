//go:build !linux && !darwin

package backup

import (
	"errors"
	"io/fs"
	"math"
	"os"
)

// tryLockDir 这个平台上没有目录锁：不清理别的进程留下的目录
func tryLockDir(*os.File) (bool, error) { return false, errors.ErrUnsupported }

// freeBytes 这个平台上不判断剩余空间，写不下时按写失败处理
func freeBytes(string) (int64, error) { return math.MaxInt64, nil }

// ownerOf 这个平台上不看属主
func ownerOf(fs.FileInfo) (uid, gid int, ok bool) { return 0, 0, false }

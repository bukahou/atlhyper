//go:build !darwin

package namedfiles

import (
	"os"
	"path/filepath"
)

// realName 真名：软链接都解析掉
func realName(path string) (string, error) { return filepath.EvalSymlinks(path) }

// realDir 还没有这个目录时照写的
func realDir(dir string) string {
	if real, err := realName(dir); err == nil {
		return real
	}
	return dir
}

// 下面两样只有 Mac 上要做：Linux 的 /proc/self/fd 是每个进程自己的，别的程序碰不到

func renumber(file *os.File) *os.File { return file }
func reaches(string, *held) bool      { return true }

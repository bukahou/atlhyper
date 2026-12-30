//go:build !darwin

package namedfiles

import "path/filepath"

// realName 真名：软链接都解析掉
func realName(path string) (string, error) { return filepath.EvalSymlinks(path) }

// realDir 还没有这个目录时照写的
func realDir(dir string) string {
	if real, err := realName(dir); err == nil {
		return real
	}
	return dir
}

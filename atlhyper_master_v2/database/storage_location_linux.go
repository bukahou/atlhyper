//go:build linux

package database

import "syscall"

// filesystemType 目录所在文件系统的类型号
func filesystemType(dir string) (int64, bool) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, false
	}
	return int64(st.Type), true //nolint:unconvert // 各架构上 Type 的整数宽度不同
}

// filesystemTypeSupported 本平台能判断文件系统
const filesystemTypeSupported = true

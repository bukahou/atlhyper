//go:build !linux

package database

// filesystemType 非 Linux 上不判断
func filesystemType(string) (int64, bool) { return 0, false }

// filesystemTypeSupported 本平台能判断文件系统
const filesystemTypeSupported = false

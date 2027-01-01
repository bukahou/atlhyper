package database

import (
	"context"
	"errors"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// IsTransientWriteError 判断一次写入失败是否是「暂时性」的：过一会儿重试有望成功。
//
// 暂时性失败指写锁被占住等不到（驱动返回的结果码为 SQLITE_BUSY / SQLITE_LOCKED，含扩展码），或等锁期间超时。
// 典型场景是存储卡顿：正在落盘的那次写入占着锁，其余写入全部等到超时。
// 约束冲突、语法错误等不属于此类，重试也不会成功。
//
// 按驱动错误的结果码判（errors.As 取 *sqlite.Error），不看错误文字：文字像锁冲突的其他错误不算。
// transient_test.go 用真实的锁冲突守护。
func IsTransientWriteError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return true
	}
	var driverErr *sqlite.Error
	if !errors.As(err, &driverErr) {
		return false
	}
	switch driverErr.Code() & 0xff { // 低 8 位是主结果码，扩展码（如 SQLITE_BUSY_SNAPSHOT）归到它
	case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
		return true
	}
	return false
}

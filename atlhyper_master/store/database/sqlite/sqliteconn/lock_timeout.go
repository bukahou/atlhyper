package sqliteconn

import (
	"errors"

	sqlitedriver "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// IsLockTimeout 写锁被占住等不到（SQLITE_BUSY / SQLITE_LOCKED，含扩展码）。
// 按驱动错误的结果码判，不看错误文字：文字像锁冲突的其他错误不算。sqlite 包的 transient_test.go 用真实的锁冲突守护
func IsLockTimeout(err error) bool {
	var driverErr *sqlitedriver.Error
	if !errors.As(err, &driverErr) {
		return false
	}
	switch driverErr.Code() & 0xff { // 低 8 位是主结果码，扩展码（如 SQLITE_BUSY_SNAPSHOT）归到它
	case sqlite3.SQLITE_BUSY, sqlite3.SQLITE_LOCKED:
		return true
	}
	return false
}

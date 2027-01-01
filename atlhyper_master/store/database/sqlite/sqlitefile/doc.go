// Package sqlitefile 把 SQLite 库当作文件来处理的几件事：主控开着时把几个库复制成同一时刻的副本（copy.go）、
// 只读核对一份副本（inspect.go）、看有没有别的进程开着一个库（holder_*.go）。
//
// 只认文件，不认库里装的是什么；备份目录长什么样、还原怎么换文件在 backup 包
package sqlitefile

import (
	"errors"
	"net/url"
	"syscall"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"
)

// fileURI SQLite 的 URI 写法（path 须是绝对路径）；路径里的 ?、#、% 由 url 包转义，不会被当成参数
func fileURI(path string, params url.Values) string {
	u := url.URL{Scheme: "file", OmitHost: true, Path: path, RawQuery: params.Encode()}
	return u.String()
}

// resultCode 驱动错误的主结果码；不是驱动的错误时为 0（SQLITE_OK）
func resultCode(err error) int {
	var driverErr *sqlite.Error
	if !errors.As(err, &driverErr) {
		return sqlite3.SQLITE_OK
	}
	return driverErr.Code() & 0xff // 低 8 位是主结果码，扩展码归到它
}

// IsDiskFull 写不下了：SQLite 报的（SQLITE_FULL），或系统报的（磁盘满、超过配额）
func IsDiskFull(err error) bool {
	return resultCode(err) == sqlite3.SQLITE_FULL || errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EDQUOT)
}

// isDamaged 文件内容坏了：结构对不上，或根本不是 SQLite 库
func isDamaged(err error) bool {
	code := resultCode(err)
	return code == sqlite3.SQLITE_CORRUPT || code == sqlite3.SQLITE_NOTADB
}

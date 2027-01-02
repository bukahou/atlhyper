package sqlitetest

import (
	"database/sql"
	"testing"
)

// fsyncFreeConns 开几个不等落盘的连接：不够用时另开的照常等
const fsyncFreeConns = 4

// SkipFsync 测试的库不等落盘：先开好几个连接、各自关掉同步写，之后都用它们。
// 只有 SQLite 是一条连接一条连接地设；别的数据库起的时候就设好了，这里什么都不做
func SkipFsync(t testing.TB, pool *sql.DB) {
	t.Helper()
	if !isSQLite(pool) {
		return
	}
	conns := make([]*sql.Conn, fsyncFreeConns)
	pool.SetMaxIdleConns(len(conns))
	for i := range conns {
		conn, err := pool.Conn(t.Context())
		if err == nil {
			_, err = conn.ExecContext(t.Context(), "PRAGMA synchronous = OFF")
		}
		if err != nil {
			t.Fatal(err)
		}
		conns[i] = conn
	}
	for _, conn := range conns {
		_ = conn.Close()
	}
}

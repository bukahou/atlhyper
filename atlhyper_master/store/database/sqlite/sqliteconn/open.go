// Package sqliteconn 打开一个 SQLite 文件：连接参数，写不写得进，是不是等不到写锁。
// 主库（sqlite 包）与它旁边的复发日志库（store/recurjournal）都用它
package sqliteconn

import (
	"database/sql"
	"os"
	"path/filepath"
)

// OpenFile 用主库的连接参数（WAL、忙等超时、外键）打开一个 SQLite 文件（没有就建），不迁移；主库旁边的辅助库也用它。
// 因为没有权限打不开时返回 database.ErrNotWritable（写明怎么办）
func OpenFile(path string) (*sql.DB, error) {
	db, err := connectFile(path)
	if err != nil {
		return nil, explainNotWritable(path, err)
	}
	return db, nil
}

func connectFile(path string) (*sql.DB, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}

	// 驱动是 modernc.org/sqlite（纯 Go，不依赖 CGO，镜像才能交叉编译），驱动名 "sqlite"，
	// 参数写成 _pragma=xxx(value)。写错不会报错，只会静默退回默认（delete 模式 / 无 busy timeout）——
	// open_test.go 里 TestOpenSQLite_WALEnabled 与 _BusyTimeout 即为此而设。
	// foreign_keys(1)：SQLite 默认不检查外键，表结构里的 ON DELETE CASCADE 要它才生效
	db, err := sql.Open("sqlite",
		path+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(5000)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}

	if err := db.Ping(); err != nil {
		db.Close()
		return nil, err
	}

	return db, nil
}

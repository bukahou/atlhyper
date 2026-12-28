// atlhyper_master_v2/database/factory.go
// 数据库工厂函数
package database

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	// modernc.org/sqlite —— 纯 Go 实现的 SQLite，不依赖 CGO。
	// 2026-08-29 由 mattn/go-sqlite3（C 实现）换来：CGO 阻塞 Docker 交叉编译，
	// controller 因此每次构建都要在 QEMU 里模拟 arm64，耗时 10 分钟。
	// 驱动名是 "sqlite"（mattn 是 "sqlite3"），DSN 参数语法也不同 ——
	// 见 openSQLite，改动受 factory_test.go 的契约测试守护。
	_ "modernc.org/sqlite"

	"AtlHyper/common/logger"
)

var log = logger.Module("Database")

// Config 数据库配置
type Config struct {
	Type string // 目前只实现了 sqlite；其他取值启动失败
	Path string // SQLite 文件路径
	// BeforeMigrate 库打开了、写得进，执行迁移之前调一次；返回错误就不迁移、打开失败。nil = 不做什么
	BeforeMigrate func() error
}

// NewDatabase 创建数据库实例
// 打开连接并执行迁移，Repository 通过 repo.Init() 注入
func NewDatabase(cfg Config, dialect Dialect) (*DB, error) {
	var conn *sql.DB
	var err error
	var location StorageLocation

	switch cfg.Type {
	case "sqlite":
		location = storageLocationBeforeOpen(cfg.Path)
		conn, err = openSQLite(cfg.Path)
	default:
		return nil, fmt.Errorf("unsupported database type: %s", cfg.Type)
	}

	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	// 写不进的库照样能打开、能读，在这里就停下，不等到第一次写才发现
	if err := CheckWritable(context.Background(), conn, cfg.Path); err != nil {
		conn.Close()
		return nil, err
	}

	if cfg.BeforeMigrate != nil {
		if err := cfg.BeforeMigrate(); err != nil {
			conn.Close()
			return nil, err
		}
	}

	// 执行迁移
	if err := dialect.Migrate(conn); err != nil {
		conn.Close()
		return nil, fmt.Errorf("failed to migrate database: %w", err)
	}

	version, err := dialect.SchemaVersion(conn)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("failed to read schema version: %w", err)
	}

	log.Info("已连接数据库", "type", cfg.Type, "schemaVersion", version)
	logStorageLocation(location.withFilesystem())
	return &DB{Conn: conn, SchemaVersion: version}, nil
}

// logStorageLocation 启动日志写明库文件的绝对路径、新建还是沿用、所在目录能不能留住数据
func logStorageLocation(l StorageLocation) {
	state := "沿用已有的库"
	if !l.Existed {
		state = "新建"
	}
	filesystem := "判断不了"
	if l.Kind != StorageUnknown {
		filesystem = fmt.Sprintf("0x%x", l.FSType)
	}
	log.Info("库文件", "path", l.Path, "state", state, "filesystem", filesystem)
	if note := l.LoseDataNote(); note != "" {
		log.Warn(note, "dir", filepath.Dir(l.Path))
	}
}

// OpenSQLiteFile 用与主库相同的连接参数（WAL、忙等超时、外键）打开另一个 SQLite 文件（主控自己的辅助库用）；不跑主库的迁移
func OpenSQLiteFile(path string) (*sql.DB, error) {
	return openSQLite(path)
}

// openSQLite 打开 SQLite 数据库连接；因为没有权限打不开时返回 ErrNotWritable（写明怎么办）
func openSQLite(path string) (*sql.DB, error) {
	db, err := connectSQLite(path)
	if err != nil {
		return nil, explainNotWritable(path, err)
	}
	return db, nil
}

func connectSQLite(path string) (*sql.DB, error) {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0755); err != nil {
		return nil, err
	}

	// modernc 用 _pragma=xxx(value) 语法，而非 mattn 的 _journal_mode=WAL。
	// 写错不会报错，只会静默退回默认（delete 模式 / 无 busy timeout）——
	// factory_test.go 里 TestOpenSQLite_WALEnabled 与 _BusyTimeout 即为此而设。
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

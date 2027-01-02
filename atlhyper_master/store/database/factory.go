// 数据库工厂函数
package database

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"

	"AtlHyper/common/logger"
)

var log = logger.Module("Database")

// Config 数据库配置
type Config struct {
	Type string // 哪一种，见 EngineFor；没登记的启动失败
	Path string // 库文件的路径（Engine.KeptInLocalFile 的才看它）
	// DSN 连接地址（别的那几种才看它）。里面带着密码，⛔ 不写进日志、报错、接口
	DSN string
	// ForMigration 这一次打开是为了升级表结构：改大表可能很久，不设读写的时限（本机一个文件的不看它）
	ForMigration bool
	// BeforeMigrate 库打开了、写得进，执行迁移之前调一次；返回错误就不迁移、打开失败。nil = 不做什么
	BeforeMigrate func() error
}

// Check 连这种数据库要的那一项填了没有：本机一个文件的要路径、不能另填着连接地址，别的要连接地址。报错写明是哪个环境变量
func (cfg Config) Check(engine Engine) error {
	if engine.KeptInLocalFile() {
		if cfg.Path == "" {
			return fmt.Errorf("MASTER_DB_PATH: 没有填（MASTER_DB_TYPE 是 %s，库是本机的一个文件，要写它放在哪）", cfg.Type)
		}
		if strings.TrimSpace(cfg.DSN) != "" {
			return fmt.Errorf("MASTER_DB_DSN 与 MASTER_DB_TYPE 对不上：填了连接地址，类型却是 %s（本机的一个文件，用不上地址）。要连那个库就把 MASTER_DB_TYPE 改成它的类型，不连就把 MASTER_DB_DSN 去掉", cfg.Type)
		}
		return nil
	}
	if strings.TrimSpace(cfg.DSN) == "" {
		return fmt.Errorf("MASTER_DB_DSN: 没有填（MASTER_DB_TYPE 是 %s，要写怎么连到它）", cfg.Type)
	}
	return nil
}

// Connect 核对要的那一项填了没有，再打开，不迁移；报错里不带连接地址
func Connect(engine Engine, cfg Config) (*sql.DB, error) {
	if err := cfg.Check(engine); err != nil {
		return nil, err
	}
	conn, err := engine.Open(cfg)
	return conn, hideAddress(err, cfg.DSN)
}

// hideAddress 报错里带着连接地址的遮掉（地址里有密码，有的驱动会把它原样带进报错）；原来的错误照样认得出
func hideAddress(err error, dsn string) error {
	if err == nil || dsn == "" || !strings.Contains(err.Error(), dsn) {
		return err
	}
	return &addressHiddenError{text: strings.ReplaceAll(err.Error(), dsn, "（连接地址，不写出来）"), cause: err}
}

type addressHiddenError struct {
	text  string
	cause error
}

func (e *addressHiddenError) Error() string { return e.text }

func (e *addressHiddenError) Unwrap() error { return e.cause }

// NewDatabase 创建数据库实例
// 打开连接并执行迁移，Repository 通过 repo.Init() 注入
func NewDatabase(cfg Config) (_ *DB, err error) {
	defer func() { err = hideAddress(err, cfg.DSN) }()
	engine, err := EngineFor(cfg.Type)
	if err != nil {
		return nil, err
	}
	var location StorageLocation
	path := ""
	if engine.KeptInLocalFile() {
		path = cfg.Path
		location = storageLocationBeforeOpen(cfg.Path)
	}
	conn, err := Connect(engine, cfg)
	if err != nil {
		return nil, fmt.Errorf("failed to open database: %w", err)
	}

	// 写不进的库照样能打开、能读，在这里就停下，不等到第一次写才发现
	if err := engine.CheckWritable(context.Background(), conn, cfg); err != nil {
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
	dialect := engine.Dialect()
	if err := warnNotBackedUp(engine, conn, cfg); err != nil {
		conn.Close()
		return nil, err
	}
	if err := migrateSchema(engine, conn, cfg); err != nil {
		conn.Close()
		return nil, fmt.Errorf("failed to migrate database: %w", err)
	}

	version, err := dialect.SchemaVersion(conn)
	if err != nil {
		conn.Close()
		return nil, fmt.Errorf("failed to read schema version: %w", err)
	}

	if engine.KeptInLocalFile() {
		log.Info("已连接数据库", "type", cfg.Type, "schemaVersion", version)
		logStorageLocation(location.withFilesystem())
	} else {
		log.Info("已连接数据库", "type", cfg.Type, "database", engine.DatabaseName(cfg), "schemaVersion", version)
	}
	return &DB{Conn: conn, Engine: engine, Path: path, SchemaVersion: version}, nil
}

// migrateSchema 升级表结构。不是本机一个文件的另开一组不设时限的连接来做，做完关掉：改大表可能比平常那一组等得了的久
func migrateSchema(engine Engine, conn *sql.DB, cfg Config) error {
	if !engine.KeptInLocalFile() {
		cfg.ForMigration = true
		unhurried, err := Connect(engine, cfg)
		if err != nil {
			return err
		}
		defer unhurried.Close()
		conn = unhurried
	}
	return engine.Dialect().Migrate(conn)
}

// warnNotBackedUp 已有的库这次要升级表结构、又不由本程序备份的，升级之前留一条提醒
func warnNotBackedUp(engine Engine, conn *sql.DB, cfg Config) error {
	if engine.KeptInLocalFile() {
		return nil
	}
	from, err := engine.Dialect().SchemaVersion(conn)
	if err != nil {
		return fmt.Errorf("failed to read schema version: %w", err)
	}
	to, err := engine.CodeSchemaVersion()
	if err != nil {
		return err
	}
	if from > 0 && from < to {
		log.Warn("这一次要升级库的表结构，程序没有备份它：要退回旧版本时，只能用库自己的备份还原到升级之前",
			"type", cfg.Type, "database", engine.DatabaseName(cfg), "from", from, "to", to)
	}
	return nil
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

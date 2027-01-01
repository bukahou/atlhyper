// 数据库工厂函数
package database

import (
	"context"
	"fmt"
	"path/filepath"

	"AtlHyper/common/logger"
)

var log = logger.Module("Database")

// Config 数据库配置
type Config struct {
	Type string // 哪一种，见 EngineFor；没登记的启动失败
	Path string // 库文件的路径（Engine.KeptInLocalFile 的才看它）
	// BeforeMigrate 库打开了、写得进，执行迁移之前调一次；返回错误就不迁移、打开失败。nil = 不做什么
	BeforeMigrate func() error
}

// NewDatabase 创建数据库实例
// 打开连接并执行迁移，Repository 通过 repo.Init() 注入
func NewDatabase(cfg Config) (*DB, error) {
	engine, err := EngineFor(cfg.Type)
	if err != nil {
		return nil, err
	}
	var location StorageLocation
	if engine.KeptInLocalFile() {
		location = storageLocationBeforeOpen(cfg.Path)
	}
	conn, err := engine.Open(cfg)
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
	if engine.KeptInLocalFile() {
		logStorageLocation(location.withFilesystem())
	}
	return &DB{Conn: conn, Engine: engine, SchemaVersion: version}, nil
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

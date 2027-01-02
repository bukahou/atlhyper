// Package schemaguard 打开库、执行迁移之前核对表结构版本：只依赖 goose，不分哪种数据库，主库与复发日志库共用。
//
// goose 只往上走：库里已执行到的版本比代码认得的最新迁移新时，Up 什么也不做、照常返回，
// 旧代码就会按旧的表结构去写新表。所以先核对，库比代码新就拒绝打开。
package schemaguard

import (
	"context"
	"fmt"
	"io/fs"
	"path"

	"github.com/pressly/goose/v3"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
)

var log = logger.Module("Database.SchemaGuard")

// RefuseNewerThanCode 库里已执行到的迁移编号高于 provider 认得的最新迁移时返回 *database.SchemaNewerThanCodeError
// （errors.Is 认 database.ErrSchemaNewerThanCode）；相同或更低返回 nil。dbName 写进日志与错误（主库 / 复发日志库）
func RefuseNewerThanCode(ctx context.Context, provider *goose.Provider, dbName string) error {
	sources := provider.ListSources()
	if len(sources) == 0 {
		return fmt.Errorf("%s没有表结构迁移", dbName)
	}
	codeVersion := sources[len(sources)-1].Version
	dbVersion, err := provider.GetDBVersion(ctx)
	if err != nil {
		return fmt.Errorf("读取%s的表结构版本: %w", dbName, err)
	}
	if dbVersion > codeVersion {
		return &database.SchemaNewerThanCodeError{Database: dbName, DatabaseVersion: dbVersion, CodeVersion: codeVersion}
	}
	log.Info("表结构版本核对通过", "database", dbName, "databaseVersion", dbVersion, "codeVersion", codeVersion)
	return nil
}

// NewestMigration 迁移目录里最新的编号：不开库就知道这版代码认得的最新表结构版本。
// 编号由 goose 从文件名解析，与它执行迁移时同一个规则
func NewestMigration(migrations fs.FS) (int64, error) {
	files, err := fs.Glob(migrations, "*.sql")
	if err != nil {
		return 0, err
	}
	var newest int64
	for _, file := range files {
		version, err := goose.NumericComponent(path.Base(file))
		if err != nil {
			return 0, fmt.Errorf("迁移文件 %s: %w", file, err)
		}
		newest = max(newest, version)
	}
	if newest == 0 {
		return 0, fmt.Errorf("没有表结构迁移")
	}
	return newest, nil
}

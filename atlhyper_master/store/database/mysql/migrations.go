// 数据库迁移：按版本执行 schema/*.sql 与身份内核自己的建表语句（种子数据见 seed.go）
package mysql

import (
	"context"
	"database/sql"
	"fmt"
	"path"

	"AtlHyper/atlhyper_master/store/database/mysql/schema"
	"AtlHyper/atlhyper_master/store/database/schemaguard"
	accountstore "github.com/bukahou/akasha/pkg/idp/localaccount/sqlstore"
	"github.com/bukahou/akasha/pkg/idp/sqlschema"
	programstore "github.com/bukahou/akasha/pkg/idp/store/sqlstore"
	"github.com/pressly/goose/v3"
)

// kernelStep 身份内核的一步建表，占主库表结构的一个版本
type kernelStep struct {
	version int64
	step    sqlschema.Step
}

// kernelSteps 身份内核自己的表：语句直接用内核给的。内核加了新的一步时，在这里加一行、用下一个没用过的版本号
func kernelSteps() []kernelStep {
	return []kernelStep{
		{2, accountstore.MySQL.Migrations()[0]},
		{3, programstore.MySQL.Migrations(programstore.ComponentMCPAccess)[0]},
	}
}

func newMigrationProvider(db *sql.DB) (*goose.Provider, error) {
	var steps []*goose.Migration
	for _, k := range kernelSteps() {
		steps = append(steps, goose.NewGoMigration(k.version, &goose.GoFunc{
			RunDB: func(ctx context.Context, db *sql.DB) error { return runKernelStep(ctx, db, k.step) },
		}, nil))
	}
	provider, err := goose.NewProvider(goose.DialectMySQL, db, schema.FS,
		goose.WithDisableGlobalRegistry(true), goose.WithGoMigrations(steps...))
	if err != nil {
		return nil, fmt.Errorf("加载表结构迁移: %w", err)
	}
	return provider, nil
}

// runKernelStep 依次执行内核给的一步。MySQL 建表不在事务里：上次做到一半断掉的，已经建好的表跳过，从断掉的那一句接着做
func runKernelStep(ctx context.Context, db *sql.DB, step sqlschema.Step) error {
	for i, statement := range step.Statements {
		if _, err := db.ExecContext(ctx, statement); err != nil && errorNumber(err) != errTableExists {
			return fmt.Errorf("身份内核 %s 第 %d 步的第 %d 句: %w", step.Component, step.Version, i+1, err)
		}
	}
	return nil
}

// readSchemaVersion 已执行到的表结构迁移编号
func readSchemaVersion(ctx context.Context, db *sql.DB) (int64, error) {
	provider, err := newMigrationProvider(db)
	if err != nil {
		return 0, err
	}
	return provider.GetDBVersion(ctx)
}

// codeSchemaVersion 这版代码认得的主库最新表结构版本
func codeSchemaVersion() (int64, error) {
	newest, err := schemaguard.NewestMigration(schema.FS)
	if err != nil {
		return 0, err
	}
	for _, k := range kernelSteps() {
		newest = max(newest, k.version)
	}
	return newest, nil
}

// migrate 先按版本执行表结构迁移，再补齐种子数据。改表一律新增一个版本
func migrate(db *sql.DB) error {
	ctx := context.Background()
	provider, err := newMigrationProvider(db)
	if err != nil {
		return err
	}
	if err := schemaguard.RefuseNewerThanCode(ctx, provider, "主库"); err != nil {
		return err
	}
	results, err := provider.Up(ctx)
	for _, r := range results {
		log.Info("已执行表结构迁移", "version", r.Source.Version, "file", path.Base(r.Source.Path), "duration", r.Duration.String())
	}
	if err != nil {
		return fmt.Errorf("执行表结构迁移（做到一半的，修好原因再启动一次会接着做）: %w", err)
	}
	version, err := provider.GetDBVersion(ctx)
	if err != nil {
		return fmt.Errorf("读取表结构版本: %w", err)
	}
	if err := fillSeeds(db); err != nil {
		return err
	}
	log.Info("数据库迁移完成", "schemaVersion", version)
	return nil
}

// atlhyper_master_v2/database/sqlite/migrations.go
// 数据库迁移：按版本执行 schema/*.sql（种子数据见 seed.go）
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math"
	"path"
	"slices"

	"github.com/pressly/goose/v3"

	"AtlHyper/atlhyper_master/store/database/sqlite/schema"
	"AtlHyper/atlhyper_master/store/database/sqlite/schemaguard"
	"AtlHyper/common/logger"
)

var log = logger.Module("Migrations")

func newMigrationProvider(db *sql.DB) (*goose.Provider, error) {
	provider, err := goose.NewProvider(goose.DialectSQLite3, db, schema.FS, goose.WithDisableGlobalRegistry(true))
	if err != nil {
		return nil, fmt.Errorf("加载表结构迁移: %w", err)
	}
	return provider, nil
}

// readSchemaVersion 已执行到的表结构迁移编号
func readSchemaVersion(ctx context.Context, db *sql.DB) (int64, error) {
	provider, err := newMigrationProvider(db)
	if err != nil {
		return 0, err
	}
	return provider.GetDBVersion(ctx)
}

// CodeSchemaVersion 这版代码认得的主库最新表结构版本
func CodeSchemaVersion() (int64, error) {
	return schemaguard.NewestMigration(schema.FS)
}

// migrate 先按版本执行表结构迁移（schema/*.sql，goose），再补齐种子数据。
// 改表一律在 schema/ 下新增迁移文件；种子函数只补缺的默认值，可重复执行。
func migrate(db *sql.DB) error {
	ctx := context.Background()
	provider, err := newMigrationProvider(db)
	if err != nil {
		return err
	}
	if err := schemaguard.RefuseNewerThanCode(ctx, provider, "主库"); err != nil {
		return err
	}
	if err := applyMigrations(ctx, db, provider); err != nil {
		return fmt.Errorf("执行表结构迁移: %w", err)
	}
	version, err := provider.GetDBVersion(ctx)
	if err != nil {
		return fmt.Errorf("读取表结构版本: %w", err)
	}

	// 初始化默认 AI 模型列表
	if err := initDefaultAIModels(db); err != nil {
		return err
	}

	// 初始化默认角色预算
	if err := initDefaultRoleBudgets(db); err != nil {
		return err
	}

	log.Info("数据库迁移完成", "schemaVersion", version)
	return nil
}

// foreignKeysOffVersions 要在不检查外键的连接上执行的迁移（小 → 大）：重建被别的表引用着的表。
// SQLite 改表的约束只能重建整张表，而检查着外键时 DROP TABLE 会把 ON DELETE CASCADE 的子表一起清空；
// PRAGMA foreign_keys 在事务里不起作用，goose 又把每一份迁移（连同它的版本号）放在一个事务里，所以换一条连接，不在迁移文件里关
var foreignKeysOffVersions = []int64{109, memberListVersion}

// memberListVersion 人的账号就是成员名单的那一版：邮箱从此不能重复
const memberListVersion = 114

// applyMigrations 执行还没执行过的迁移，到最新
func applyMigrations(ctx context.Context, db *sql.DB, provider *goose.Provider) error {
	return applyMigrationsUpTo(ctx, db, provider, math.MaxInt64)
}

// applyMigrationsUpTo 执行到第 last 版为止；foreignKeysOffVersions 里的各自在另开的连接上执行，其余在主控的连接上
func applyMigrationsUpTo(ctx context.Context, db *sql.DB, provider *goose.Provider, last int64) error {
	current, err := provider.GetDBVersion(ctx)
	if err != nil {
		return err
	}
	for _, version := range foreignKeysOffVersions {
		if version <= current || version > last {
			continue
		}
		if err := logMigrations(provider.UpTo(ctx, version-1)); err != nil {
			return err
		}
		done := func() error { return nil }
		if version == memberListVersion {
			if done, err = watchMemberList(ctx, db); err != nil {
				return err
			}
		}
		if err := withForeignKeysOff(ctx, db, func(p *goose.Provider) error {
			return logMigrations(p.UpTo(ctx, version))
		}); err != nil {
			return err
		}
		if err := done(); err != nil {
			return err
		}
	}
	return logMigrations(provider.UpTo(ctx, last))
}

// watchMemberList 记下现在哪些人有邮箱、预先批准的里有几个已经是成员；返回的那个在迁移之后调，把两件不声不响的事各写一行日志：
// 因为和别人同一个邮箱而让出来的（只写编号），预先批准的没有搬的（只写几个）
func watchMemberList(ctx context.Context, db *sql.DB) (report func() error, err error) {
	const people = `SELECT id FROM users WHERE kind IN ('local', 'social') AND `
	had, err := selectIDs(ctx, db, people+`trim(email) <> ''`)
	if err != nil {
		return nil, fmt.Errorf("查哪些人有邮箱: %w", err)
	}
	already, err := selectIDs(ctx, db, `SELECT p.rowid FROM preapproved_emails p WHERE EXISTS (SELECT 1 FROM users u
		WHERE u.kind IN ('local', 'social') AND u.status IN (0, 1) AND lower(trim(u.email)) = lower(trim(p.email)))`)
	if err != nil {
		return nil, fmt.Errorf("查预先批准的有几个已经是成员: %w", err)
	}
	return func() error {
		if len(already) > 0 {
			log.Info("预先批准的邮箱里，这几个已经是成员：等级照他们现在的，预先批准的那条不要了", "count", len(already))
		}
		without, err := selectIDs(ctx, db, people+`email IS NULL ORDER BY id`)
		if err != nil {
			return fmt.Errorf("查哪些人没有邮箱: %w", err)
		}
		gaveUp := slices.DeleteFunc(without, func(id int64) bool { return !slices.Contains(had, id) })
		if len(gaveUp) > 0 {
			log.Warn("几个账号原来填着同一个邮箱，而一个邮箱只能属于一个人：这几个让出了邮箱，账号都在。成员的由管理员在成员页改；管理员自己的在「我的账号」里补，要先配好发信", "user_ids", gaveUp)
		}
		return nil
	}, nil
}

func selectIDs(ctx context.Context, db *sql.DB, query string) ([]int64, error) {
	rows, err := db.QueryContext(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// withForeignKeysOff 给 db 的那个库文件另开一条不检查外键的连接，在上面迁移；之后关掉。
// 这份迁移做到一半失败、进程被杀时，SQLite 退回它开始之前的样子，版本号也没记，下次启动接着做
func withForeignKeysOff(ctx context.Context, db *sql.DB, run func(*goose.Provider) error) (err error) {
	file, err := databaseFile(ctx, db)
	if err != nil {
		return err
	}
	other, err := sql.Open("sqlite", file+"?_pragma=busy_timeout(5000)&_pragma=foreign_keys(0)")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, other.Close()) }()
	provider, err := newMigrationProvider(other)
	if err != nil {
		return err
	}
	return run(provider)
}

// databaseFile 这个连接打开的库文件
func databaseFile(ctx context.Context, db *sql.DB) (string, error) {
	var file string
	if err := db.QueryRowContext(ctx, `SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&file); err != nil {
		return "", fmt.Errorf("读库文件的路径: %w", err)
	}
	if file == "" {
		return "", errors.New("库不在文件里，不能另开连接迁移")
	}
	return file, nil
}

// logMigrations 每执行一份记一行
func logMigrations(results []*goose.MigrationResult, err error) error {
	for _, r := range results {
		log.Info("已执行表结构迁移", "version", r.Source.Version, "file", path.Base(r.Source.Path), "duration", r.Duration.String())
	}
	return err
}

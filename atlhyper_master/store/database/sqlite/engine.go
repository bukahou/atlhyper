package sqlite

import (
	"context"
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqliteconn"
	accountstore "github.com/bukahou/akasha/pkg/idp/localaccount/sqlstore"
	programstore "github.com/bukahou/akasha/pkg/idp/store/sqlstore"
)

// Engine SQLite 的一套（MASTER_DB_TYPE=sqlite）
type Engine struct{}

var _ database.Engine = Engine{}

func init() { database.RegisterEngine("sqlite", Engine{}) }

func (Engine) Open(cfg database.Config) (*sql.DB, error) { return sqliteconn.OpenFile(cfg.Path) }

// OpenPlaceholder 空的内存库：连接一关就没了，不碰磁盘
func (Engine) OpenPlaceholder() (*sql.DB, error) { return sql.Open("sqlite", ":memory:") }

func (Engine) CheckWritable(ctx context.Context, conn *sql.DB, cfg database.Config) error {
	return sqliteconn.CheckWritable(ctx, conn, cfg.Path)
}

func (Engine) IsLockTimeout(err error) bool { return sqliteconn.IsLockTimeout(err) }

func (Engine) Dialect() database.Dialect { return NewDialect() }

func (Engine) CodeSchemaVersion() (int64, error) { return CodeSchemaVersion() }

func (Engine) KernelDialects() database.KernelDialects {
	return database.KernelDialects{LocalAccounts: accountstore.SQLite, ProgramAccess: programstore.SQLite}
}

func (Engine) DatabaseName(cfg database.Config) string { return cfg.Path }

func (Engine) KeptInLocalFile() bool { return true }

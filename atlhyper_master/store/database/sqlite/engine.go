package sqlite

import (
	"context"
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/sqlite/sqliteconn"
	"AtlHyper/atlhyper_master/store/recurjournal"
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

// IsRolledBack SQLite 同一时刻只有一个写，没有撞上被退回的
func (Engine) IsRolledBack(error) bool { return false }

func (Engine) Dialect() database.Dialect { return NewDialect() }

func (Engine) CodeSchemaVersion() (int64, error) { return CodeSchemaVersion() }

// OpenRecurrenceJournal 主库旁边自己的一个文件：一个文件只有一把写锁，和主库放在一起就会跟着主库一起等
func (Engine) OpenRecurrenceJournal(db *database.DB) (database.RecurrenceJournal, string, error) {
	file := recurjournal.PathBeside(db.Path)
	journal, err := recurjournal.OpenRecurrenceJournal(file)
	if err != nil {
		return nil, file, err
	}
	return journal, file, nil
}

func (Engine) KernelDialects() database.KernelDialects {
	return database.KernelDialects{LocalAccounts: accountstore.SQLite, ProgramAccess: programstore.SQLite}
}

func (Engine) DatabaseName(cfg database.Config) string { return cfg.Path }

func (Engine) KeptInLocalFile() bool { return true }

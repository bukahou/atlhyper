package mysql

import (
	"context"
	"database/sql"

	"AtlHyper/atlhyper_master/store/database"
	accountstore "github.com/bukahou/akasha/pkg/idp/localaccount/sqlstore"
	programstore "github.com/bukahou/akasha/pkg/idp/store/sqlstore"
	driver "github.com/go-sql-driver/mysql"
)

// Engine MySQL 与同一个协议的 TiDB 的一套（MASTER_DB_TYPE=mysql）
type Engine struct{}

var _ database.Engine = Engine{}

func init() { database.RegisterEngine("mysql", Engine{}) }

// Open 库要先建好，程序只建里面的表
func (Engine) Open(cfg database.Config) (*sql.DB, error) { return open(cfg) }

// OpenPlaceholder 指着保留给文档用的地址，不拨号：sql.OpenDB 要到第一次读写才连
func (Engine) OpenPlaceholder() (*sql.DB, error) {
	cfg := driver.NewConfig()
	cfg.Net, cfg.Addr, cfg.DBName = "tcp", "192.0.2.1:3306", "placeholder"
	connector, err := driver.NewConnector(cfg)
	if err != nil {
		return nil, err
	}
	return sql.OpenDB(connector), nil
}

func (Engine) CheckWritable(ctx context.Context, conn *sql.DB, cfg database.Config) error {
	return checkWritable(ctx, conn, cfg)
}

func (Engine) IsLockTimeout(err error) bool { return isLockTimeout(err) }

func (Engine) IsRolledBack(err error) bool { return rolledBack(err) }

func (Engine) Dialect() database.Dialect { return NewDialect() }

func (Engine) CodeSchemaVersion() (int64, error) { return codeSchemaVersion() }

// OpenRecurrenceJournal 就在主库里（pending_recurrences）：MySQL 锁的是行，别的事务占着锁时照样写得进，不用另外放一处
func (Engine) OpenRecurrenceJournal(db *database.DB) (database.RecurrenceJournal, string, error) {
	return recurrenceJournal{db.Conn}, "", nil
}

func (Engine) KernelDialects() database.KernelDialects {
	return database.KernelDialects{LocalAccounts: accountstore.MySQL, ProgramAccess: programstore.MySQL}
}

func (Engine) DatabaseName(cfg database.Config) string { return databaseName(cfg) }

func (Engine) KeptInLocalFile() bool { return false }

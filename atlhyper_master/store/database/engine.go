package database

import (
	"context"
	"database/sql"
	"fmt"

	accountstore "github.com/bukahou/akasha/pkg/idp/localaccount/sqlstore"
	programstore "github.com/bukahou/akasha/pkg/idp/store/sqlstore"
)

// Engine 一种数据库的一套。是哪一种只由 EngineFor 按 MASTER_DB_TYPE 定，之后因种类而不同的事都问它，⛔ 别处不认是哪一种
type Engine interface {
	// Open 打开 cfg 指的库（没有就建），不迁移；因为没有权限打不开时返回 ErrNotWritable（写明怎么办）。
	// 报错里 ⛔ 不带 cfg.DSN 里的密码。调用方用 Connect
	Open(cfg Config) (*sql.DB, error)
	// OpenPlaceholder 占位的连接：只用来把要库的模块装配一遍、看配置写没写对，不读写
	OpenPlaceholder() (*sql.DB, error)
	// CheckWritable 真写一次再退回，写不进时返回 ErrNotWritable（写明怎么办）；库里什么都不留下。
	// 等不到写锁的不算：有人正在写，说明写得进
	CheckWritable(ctx context.Context, conn *sql.DB, cfg Config) error
	// IsLockTimeout 是不是等不到写锁。只认自己的驱动给的错误，别的都返回 false；调用方用 IsTransientWriteError
	IsLockTimeout(err error) bool
	// IsRolledBack 是不是与同时进行的别的写撞上、整个事务已经被退回（死锁里被选中的那一个），从头再做一次多半就成。
	// 同一时刻只有一个写的那种没有这回事，返回 false；等锁等到超时的不算。调用方用 database.IsRolledBack
	IsRolledBack(err error) bool
	// Dialect 语句的写法与扫描
	Dialect() Dialect
	// CodeSchemaVersion 这版代码认得的最新表结构版本
	CodeSchemaVersion() (int64, error)
	// OpenRecurrenceJournal 打开 db 这个主库的复发日志（没有就建），放在哪由这种数据库定。
	// file 是它自己单独的那个文件（打不开时也写明），写进日志用；放在主库里的为空
	OpenRecurrenceJournal(db *DB) (journal RecurrenceJournal, file string, err error)
	// KernelDialects 身份内核自己的表用哪种写法
	KernelDialects() KernelDialects
	// DatabaseName 库叫什么，写进日志与报错：本机一个文件的是它的路径，别的只有库名，⛔ 不带地址、用户名、密码
	DatabaseName(cfg Config) string
	// KeptInLocalFile 库就是 cfg.Path 指的那一个文件，由本程序拷着备份与还原（store/backup）。
	// 为假时：连接地址必填（cfg.DSN），升级前不自动留备份，backup / restore 子命令拒绝，启动日志写库名、不写库文件在哪
	KeptInLocalFile() bool
}

// KernelDialects 身份内核（github.com/bukahou/akasha/pkg/idp）分两处存：本地账号、外部程序的连接，各有一份写法
type KernelDialects struct {
	LocalAccounts accountstore.Dialect
	ProgramAccess programstore.Dialect
}

// engines 登记过的，键是 MASTER_DB_TYPE 的取值
var engines = map[string]Engine{}

// RegisterEngine 登记一种数据库。由那一种自己的包在 init 里调（之后只读，所以不加锁）；
// 程序认得哪几种，看 store/database/engines 引用了谁
func RegisterEngine(name string, engine Engine) {
	if _, taken := engines[name]; taken || name == "" {
		panic(fmt.Sprintf("数据库类型 %q 是空的或登记了两次", name))
	}
	engines[name] = engine
}

// EngineFor 按 MASTER_DB_TYPE 取那一套；没登记的返回错误
func EngineFor(name string) (Engine, error) {
	engine, known := engines[name]
	if !known {
		return nil, fmt.Errorf("unsupported database type: %s", name)
	}
	return engine, nil
}

package mysql

import (
	"cmp"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/common/logger"
	driver "github.com/go-sql-driver/mysql"
)

// log 与 store/database 同一个模块名
var log = logger.Module("Database")

const (
	// connectTimeout 连接地址里没写 timeout 时，连不上多久算失败
	connectTimeout = 10 * time.Second
	// silenceLimit 连接地址里没写 readTimeout、writeTimeout 时，服务端多久不回话算断了：提交那一步不看 ctx，
	// 没有时限的话会一直占着这条连接
	silenceLimit   = 30 * time.Second
	maxConnections = 20
	// connectionLife 一条连接最多用多久：比服务端与中间的转发断开闲置连接的时间短，不会拿到已经断了的
	connectionLife = 3 * time.Minute
)

// errBadAddress 连接地址读不懂。⛔ 不带驱动的原话：它会引用读不懂的那一段，密码里有 @、/ 时那一段就是密码
var errBadAddress = errors.New("MASTER_DB_DSN: 连接地址读不懂，要写成 用户名:密码@tcp(主机:端口)/库名")

// connectConfig 连接地址加上主控要的设置：地址里写了别的也照这里的
func connectConfig(cfg database.Config) (*driver.Config, error) {
	parsed, err := driver.ParseDSN(cfg.DSN)
	if err != nil {
		return nil, errBadAddress
	}
	if parsed.DBName == "" {
		return nil, errors.New("MASTER_DB_DSN: 连接地址里没有写库名，要写成 用户名:密码@tcp(主机:端口)/库名")
	}
	parsed.Timeout = cmp.Or(parsed.Timeout, connectTimeout)
	parsed.ReadTimeout = cmp.Or(parsed.ReadTimeout, silenceLimit)
	parsed.WriteTimeout = cmp.Or(parsed.WriteTimeout, silenceLimit)
	if cfg.ForMigration {
		parsed.ReadTimeout, parsed.WriteTimeout = 0, 0
	}
	parsed.Collation = "utf8mb4_bin"
	parsed.ParseTime = true
	parsed.Loc = time.UTC
	parsed.ClientFoundRows = true // 影响行数给「条件对上几行」：仓库层拿 0 行当不存在，值改成一样的也要算对上
	parsed.MultiStatements = false
	if parsed.Params == nil {
		parsed.Params = map[string]string{}
	}
	parsed.Params["time_zone"] = "'+00:00'"
	// 超长、超范围的写入报错，不截断；反斜杠与双引号照 MySQL 的默认
	parsed.Params["sql_mode"] = "'STRICT_ALL_TABLES,ONLY_FULL_GROUP_BY,NO_ZERO_IN_DATE,NO_ZERO_DATE,ERROR_FOR_DIVISION_BY_ZERO,NO_ENGINE_SUBSTITUTION'"
	return parsed, nil
}

func open(cfg database.Config) (*sql.DB, error) {
	parsed, err := connectConfig(cfg)
	if err != nil {
		return nil, err
	}
	db, err := connect(parsed)
	if err != nil {
		return nil, err
	}
	kind, err := askServer(context.Background(), db)
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	if !cfg.ForMigration { // 升级用的那一组与它连的是同一台，说一次就够
		kind.warn(parsed.DBName)
	}
	if !kind.adapt(parsed) {
		return db, nil
	}
	_ = db.Close()
	return connect(parsed)
}

func connect(parsed *driver.Config) (*sql.DB, error) {
	connector, err := driver.NewConnector(parsed)
	if err != nil {
		return nil, errBadAddress
	}
	db := sql.OpenDB(retryingConnector{connector})
	db.SetMaxOpenConns(maxConnections)
	db.SetMaxIdleConns(maxConnections)
	db.SetConnMaxLifetime(connectionLife)
	if err := db.Ping(); err != nil {
		_ = db.Close()
		return nil, explainConnect(parsed, err)
	}
	return db, nil
}

// explainConnect 连不上时写明连的是哪台、哪个库（⛔ 不带用户名与密码）、多半是什么缘故
func explainConnect(cfg *driver.Config, err error) error {
	where := fmt.Sprintf("%s 上的库 %s", cfg.Addr, cfg.DBName)
	switch errorNumber(err) {
	case errUnknownDatabase:
		return fmt.Errorf("%s 不存在：先在那台上建好这个库（CREATE DATABASE），再启动: %w", where, err)
	case errAccessDenied, errDatabaseAccessDenied:
		return fmt.Errorf("%s 不让这个账号进：核对 MASTER_DB_DSN 里的用户名与密码，与这个账号对这个库的权限: %w", where, err)
	}
	return fmt.Errorf("连不上 %s: %w", where, err)
}

const writeCheckTable = "atlhyper_write_check"

// checkWritable 真的建一张表、写一行再删掉：MySQL 建表不在事务里，退不回去，所以自己删。
// 建表、删表升级时都要用，只有写数据的权限也不够
func checkWritable(ctx context.Context, conn *sql.DB, cfg database.Config) error {
	for _, statement := range []string{
		`CREATE TABLE IF NOT EXISTS ` + writeCheckTable + ` (id BIGINT PRIMARY KEY) ENGINE=InnoDB`, // 上一次删之前断掉的会留着
		`REPLACE INTO ` + writeCheckTable + ` (id) VALUES (1)`,
		`DROP TABLE ` + writeCheckTable,
	} {
		if _, err := conn.ExecContext(ctx, statement); err != nil {
			if isLockTimeout(err) {
				log.Warn("启动时试写库没等到锁，照常启动", "database", databaseName(cfg), "err", err)
				return nil
			}
			return explainNotWritable(cfg, err)
		}
	}
	return nil
}

type notWritableError struct {
	database string
	cause    error
}

func (e *notWritableError) Unwrap() []error { return []error{database.ErrNotWritable, e.cause} }

func (e *notWritableError) Error() string {
	return fmt.Sprintf("%s：库 %s。给 MASTER_DB_DSN 里的那个账号这个库的全部权限（GRANT ALL PRIVILEGES ON 库名.* TO 账号），"+
		"升级时要建表、改表；账号没有问题时，看连的是不是只读的那一台（%v）", database.ErrNotWritable, e.database, e.cause)
}

// explainNotWritable 因为账号没有权限、连的是只读的那一台而写不进时，换成写明怎么办的错误；别的原样返回
func explainNotWritable(cfg database.Config, err error) error {
	switch errorNumber(err) {
	case errDatabaseAccessDenied, errTableAccessDenied, errReadOnlyOption, errReadOnlyMode, errReadOnlyTransaction:
		return &notWritableError{database: databaseName(cfg), cause: err}
	}
	return err
}

func databaseName(cfg database.Config) string {
	parsed, err := driver.ParseDSN(cfg.DSN)
	if err != nil || parsed.DBName == "" {
		return "（连接地址里没有读出库名）"
	}
	return parsed.DBName
}

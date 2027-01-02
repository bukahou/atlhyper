package mysql

import (
	"context"
	"database/sql"
	"fmt"
	"maps"

	driver "github.com/go-sql-driver/mysql"
)

// TiDB 自己的系统变量，MySQL 没有：有第一个的就是 TiDB。第二个是它管不管 CHECK 约束，老版本没有这个变量、也不管
const (
	tidbTransactionMode  = "tidb_txn_mode"
	tidbCheckConstraints = "tidb_enable_check_constraint"
)

// tidbSession 连的是 TiDB 时每条连接另设的。两样都是为了一件事：事务里等到了别人让出来的锁，接着读到的是他写完之后的样子。
// MySQL 的可重复读到第一次平常的读才定下「看到哪一刻」，TiDB 在开事务时就定了，等到锁也还是开始那一刻，所以改成每一句各看最新的；
// 这只在悲观事务里算数，从很老的版本升上来的集群默认还是乐观的
var tidbSession = map[string]string{
	"transaction_isolation": "'READ-COMMITTED'",
	tidbTransactionMode:     "'pessimistic'",
}

// server 连着的这一台
type server struct {
	tidb bool
	// ignoresChecks 表结构里的 CHECK 约束它不管：建表时写的直接丢掉
	ignoresChecks bool
}

func askServer(ctx context.Context, conn *sql.DB) (server, error) {
	rows, err := conn.QueryContext(ctx, `SHOW GLOBAL VARIABLES WHERE Variable_name IN ('`+tidbTransactionMode+`', '`+tidbCheckConstraints+`')`)
	if err != nil {
		return server{}, fmt.Errorf("问服务端是哪一种: %w", err)
	}
	defer rows.Close()
	settings := map[string]string{}
	for rows.Next() {
		var name, value string
		if err := rows.Scan(&name, &value); err != nil {
			return server{}, fmt.Errorf("问服务端是哪一种: %w", err)
		}
		settings[name] = value
	}
	return serverFrom(settings), rows.Err()
}

func serverFrom(settings map[string]string) server {
	_, tidb := settings[tidbTransactionMode]
	return server{tidb: tidb, ignoresChecks: tidb && settings[tidbCheckConstraints] != "ON"}
}

// adapt 按这一台改每条连接的设置；不用改的返回 false
func (s server) adapt(cfg *driver.Config) bool {
	if s.tidb {
		maps.Copy(cfg.Params, tidbSession)
	}
	return s.tidb
}

func (s server) warn(database string) {
	if s.ignoresChecks {
		log.Warn("这台 TiDB 没有打开 "+tidbCheckConstraints+"：表结构里「这一列只能是这几种值」一类的约束不起作用，值写错了库里不拦，别的照常。"+
			"要有这一层，在第一次启动（建表）之前执行 SET GLOBAL "+tidbCheckConstraints+" = ON；表已经建好的，打开也补不回来", "database", database)
	}
}

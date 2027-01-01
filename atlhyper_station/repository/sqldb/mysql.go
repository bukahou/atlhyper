package sqldb

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"strconv"
	"strings"

	"github.com/go-sql-driver/mysql"

	"AtlHyper/model_v3/middleware"
)

// 它自己的错误代号
const (
	mysqlTooMany       = 1040
	mysqlRejected      = 1045
	mysqlNoSuchCommand = 1064
	mysqlUserFull      = 1203
	mysqlNoPassword    = 1698 // 这个用户不许用密码登录
)

// silent 驱动自己的日志不要：没有问成是哪一种，由页面说
type silent struct{}

func (silent) Print(...any) {}

func mysqlConnector(account middleware.Account, address string, dial *dialer) (driver.Connector, error) {
	settings := mysql.NewConfig()
	settings.Net, settings.Addr, settings.User, settings.Passwd = "tcp", address, account.Username, string(account.Password)
	settings.DialFunc, settings.Logger = dial.DialContext, silent{}
	// ⛔ 有的登录办法是把密码原样发过去；对方不会加密时也不改成不加密的
	settings.AllowCleartextPasswords, settings.AllowFallbackToPlaintext = false, false
	if account.TLS {
		settings.TLS = encrypted()
	}
	return mysql.NewConnector(settings)
}

func askMySQL(ctx context.Context, conn *sql.Conn) (out middleware.DatabaseAnswer, err error) {
	var readOnly string
	about := conn.QueryRowContext(ctx, "SELECT @@version, @@max_connections, @@read_only, @@innodb_buffer_pool_size")
	if err := about.Scan(&out.Version, &out.MaxConnections, &readOnly, &out.BufferBytes); err != nil {
		return out, err
	}
	out.Version, _, _ = strings.Cut(out.Version, "-") // 8.4.3、11.4.4-MariaDB-ubu2404

	// 8.0.22 起与 MariaDB 10.5 起是 REPLICA，更早的只有 SLAVE
	sources, err := rowsByName(ctx, conn, "SHOW REPLICA STATUS")
	refused := (*mysql.MySQLError)(nil)
	if errors.As(err, &refused) && refused.Number == mysqlNoSuchCommand {
		sources, err = rowsByName(ctx, conn, "SHOW SLAVE STATUS")
	}
	if errors.As(err, &refused) {
		return out, nil // 账号没有看复制的权限：是主是从、断没断都说不准，不写
	}
	if err != nil {
		return out, err
	}
	if len(sources) == 0 {
		if readOnly == "0" || readOnly == "OFF" { // MariaDB 12 起不只有开与关，答的是名字
			primary := true
			out.Primary = &primary
		}
		return out, nil
	}
	primary := false
	out.Primary, out.Replication = &primary, replicationOf(sources)
	return out, nil
}

// replicationOf 跟着几个主时，一个断了就算断，落后取最多的。取与放是两个线程，停了哪个都不再跟
func replicationOf(sources []map[string]string) *middleware.Replication {
	out := &middleware.Replication{LinkUp: true}
	for _, one := range sources {
		either := func(now, before string) string {
			if v, ok := one[now]; ok {
				return v
			}
			return one[before]
		}
		if either("Replica_IO_Running", "Slave_IO_Running") != "Yes" || either("Replica_SQL_Running", "Slave_SQL_Running") != "Yes" {
			out.LinkUp = false
		}
		if behind, err := strconv.ParseInt(either("Seconds_Behind_Source", "Seconds_Behind_Master"), 10, 64); err == nil && (out.LagSeconds == nil || behind > *out.LagSeconds) {
			out.LagSeconds = &behind
		}
	}
	return out
}

// rowsByName 每行按列名取；空值没有那一项。有哪些列各版本不一样
func rowsByName(ctx context.Context, conn *sql.Conn, question string) (out []map[string]string, err error) {
	rows, err := conn.QueryContext(ctx, question)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	names, err := rows.Columns()
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		cells, into := make([]sql.NullString, len(names)), make([]any, len(names))
		for i := range cells {
			into[i] = &cells[i]
		}
		if err := rows.Scan(into...); err != nil {
			return nil, err
		}
		row := map[string]string{}
		for i, name := range names {
			if cells[i].Valid {
				row[name] = cells[i].String
			}
		}
		out = append(out, row)
	}
	return out, rows.Err()
}

func mysqlState(err error) string {
	refused := (*mysql.MySQLError)(nil)
	switch {
	case errors.Is(err, mysql.ErrInvalidConn): // 没有答完就断了
		return middleware.StateUnreachable
	case !errors.As(err, &refused):
		return ""
	}
	switch refused.Number {
	case mysqlRejected, mysqlNoPassword:
		return middleware.StateAccountRejected
	case mysqlTooMany, mysqlUserFull:
		return middleware.StateFull
	}
	return middleware.StateRefused
}

// speaksMySQL 它先开口：三个字节的长度、一个字节的序号
func speaksMySQL(head []byte) bool {
	if len(head) < 3 {
		return true
	}
	size := int(head[0]) | int(head[1])<<8 | int(head[2])<<16
	return size > 0 && size <= maxMessage
}

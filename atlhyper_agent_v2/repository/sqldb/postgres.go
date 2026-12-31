package sqldb

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"encoding/binary"
	"errors"
	"net"
	"strings"
	"time"

	"github.com/lib/pq"

	"AtlHyper/model_v3/middleware"
)

// postgresStatus 备库的落后：收到的都放完了就是 0，不看上一笔是多久以前的（主上没有人写时它会一直变大）。
// primary_conninfo 里可能有密码，只问写没写
const postgresStatus = `SELECT current_setting('server_version'), pg_is_in_recovery(), current_setting('max_connections')::bigint, pg_postmaster_start_time(),
	coalesce(current_setting('primary_conninfo', true), '') <> '', (SELECT count(*) > 0 FROM pg_stat_wal_receiver WHERE status = 'streaming'),
	CASE WHEN pg_last_wal_receive_lsn() = pg_last_wal_replay_lsn() THEN 0 ELSE extract(epoch FROM now() - pg_last_xact_replay_timestamp())::bigint END`

// postgresConnector 驱动只收一整串的写法。⚠️ 这一串里有密码：写坏了的话它的报错会带上一段，所以每一项都包好
func postgresConnector(account middleware.Account, address string, dial *dialer) (driver.Connector, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil {
		return nil, err
	}
	mode := "disable"
	if account.TLS {
		mode = "require" // 只加密，不核对是谁
	}
	var settings strings.Builder
	for _, one := range [][2]string{
		{"host", host}, {"port", port}, {"user", account.Username}, {"password", string(account.Password)},
		{"dbname", "postgres"}, {"sslmode", mode}, {"application_name", "atlhyper"},
	} {
		settings.WriteString(one[0] + "='" + postgresQuote.Replace(one[1]) + "' ")
	}
	connector, err := pq.NewConnector(settings.String())
	if err != nil {
		return nil, err
	}
	connector.Dialer(dial)
	return connector, nil
}

var postgresQuote = strings.NewReplacer(`\`, `\\`, `'`, `\'`)

func askPostgres(ctx context.Context, conn *sql.Conn) (out middleware.DatabaseAnswer, err error) {
	var standby, follows, streaming bool
	var started time.Time
	var behind sql.NullInt64
	if err := conn.QueryRowContext(ctx, postgresStatus).Scan(&out.Version, &standby, &out.MaxConnections, &started, &follows, &streaming, &behind); err != nil {
		return out, err
	}
	primary := !standby
	started = started.UTC()
	out.Version, _, _ = strings.Cut(out.Version, " ") // 17.2 (Debian 17.2-1.pgdg120+1)
	out.Primary, out.StartedAt = &primary, &started
	if standby && follows { // 没有写跟着谁的是靠归档的文件恢复的，没有连接可断
		out.Replication = &middleware.Replication{LinkUp: streaming}
		if behind.Valid {
			seconds := max(behind.Int64, 0)
			out.Replication.LagSeconds = &seconds
		}
	}
	return out, nil
}

// postgresState 按它给的 SQLSTATE 分，不看文案
func postgresState(err error) string {
	refused := (*pq.Error)(nil)
	if !errors.As(err, &refused) {
		return ""
	}
	switch refused.Code {
	case "28P01": // 密码不对，没有这个用户也这样答
		return middleware.StateAccountRejected
	case "53300":
		return middleware.StateFull
	case "57P03", "57P01": // 正在起来、正在停
		return middleware.StateUnreachable
	}
	return middleware.StateRefused // 28000 是 pg_hba 不让这样连，42501 是没有 pg_monitor
}

// speaksPostgres 每句话是一个字母加长度。问能不能加密时只答一个字母：S、N
func speaksPostgres(head []byte) bool {
	if !strings.ContainsRune("RENSv", rune(head[0])) {
		return false
	}
	return len(head) < 5 || binary.BigEndian.Uint32(head[1:]) <= maxMessage
}

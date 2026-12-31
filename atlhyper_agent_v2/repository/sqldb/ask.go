// Package sqldb 用用户给的只读账号登录 PostgreSQL、MySQL，问几句官方接收器不给的：最多接几个连接、是主是从、复制断没断。
// 登不上时说得出是连不上、账号不对，还是不给看：接收器只在自己的日志里记一行，分不出来。
//
// 登录用的是官方接收器带着的那两家驱动。⛔ 任何回答、日志里都不带账号与密码：驱动的报错只拿来分是哪一种，不往外给。
package sqldb

import (
	"context"
	"crypto/tls"
	"database/sql"
	"database/sql/driver"
	"errors"
	"io"
	"net"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/model_v3/middleware"
)

const (
	askTimeout = 5 * time.Second
	// maxMessage 正常几百字节；答的多半不是数据库时不往下读
	maxMessage = 1 << 20
)

type statusRepository struct{}

// NewStatusRepository 创建问数据库的仓库
func NewStatusRepository() repository.DatabaseStatusRepository { return statusRepository{} }

// database 一种数据库：用哪家的驱动连，连上问什么，它的报错怎么分
type database struct {
	connector func(account middleware.Account, address string, dial *dialer) (driver.Connector, error)
	ask       func(ctx context.Context, conn *sql.Conn) (middleware.DatabaseAnswer, error)
	// stateOf 它明着不答应的是哪一种；空的是没有答话，或不是它的报错
	stateOf func(error) string
	// speaks 连上之后对方说的头几个字节像不像它
	speaks func(head []byte) bool
}

var databases = map[string]database{
	middleware.KindPostgreSQL: {postgresConnector, askPostgres, postgresState, speaksPostgres},
	middleware.KindMySQL:      {mysqlConnector, askMySQL, mysqlState, speaksMySQL},
}

// AskDatabase 见 repository.DatabaseStatusRepository
func (statusRepository) AskDatabase(ctx context.Context, address string, account middleware.Account) middleware.DatabaseAnswer {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()
	kind := databases[account.Kind]
	dial := &dialer{ctx: ctx, speaks: kind.speaks}
	answer, err := kind.login(ctx, address, account, dial)
	if err == nil {
		answer.State = middleware.StateOK
		return answer
	}
	return middleware.DatabaseAnswer{State: kind.why(err, dial)}
}

func (k database) login(ctx context.Context, address string, account middleware.Account, dial *dialer) (out middleware.DatabaseAnswer, err error) {
	connector, err := k.connector(account, address, dial)
	if err != nil {
		return out, err
	}
	db := sql.OpenDB(onlyOnce{connector})
	defer db.Close()
	conn, err := db.Conn(ctx)
	if err != nil {
		return out, err
	}
	defer conn.Close()
	return k.ask(ctx, conn)
}

// why 没有问成是哪一种
func (k database) why(err error, dial *dialer) string {
	if dial.stranger {
		return middleware.StateRefused // 答的不是这种数据库的话
	}
	if state := k.stateOf(err); state != "" {
		return state
	}
	switch timeout := net.Error(nil); {
	case !dial.reached, dial.ctx.Err() != nil, errors.As(err, &timeout), errors.Is(err, errHungUp),
		errors.Is(err, io.EOF), errors.Is(err, io.ErrUnexpectedEOF), errors.Is(err, driver.ErrBadConn), errors.Is(err, net.ErrClosed):
		return middleware.StateUnreachable
	}
	return middleware.StateRefused // 登录的办法不会、不会加密、证明不了自己知道密码
}

var errHungUp = errors.New("没有答完就断了")

// onlyOnce 连不上时 database/sql 会再试两次：一分钟问一遍，不用试；连上又不登录的次数多了，MySQL 会把这个地址拦掉
type onlyOnce struct{ driver.Connector }

func (c onlyOnce) Connect(ctx context.Context) (driver.Conn, error) {
	conn, err := c.Connector.Connect(ctx)
	if errors.Is(err, driver.ErrBadConn) {
		return nil, errHungUp
	}
	return conn, err
}

// dialer 问一次用一个：记着连没连上、答的像不像。到了时限连接一定断，不管驱动自己守不守时
type dialer struct {
	ctx      context.Context
	speaks   func([]byte) bool
	reached  bool
	stranger bool
}

func (d *dialer) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	conn, err := (&net.Dialer{}).DialContext(ctx, network, address)
	if err != nil {
		return nil, err
	}
	d.reached = true
	context.AfterFunc(d.ctx, func() { _ = conn.Close() })
	return &firstLook{Conn: conn, dial: d}, nil
}

// Dial、DialTimeout 驱动的接口里有，给的是带 ctx 的那一个时不会用到
func (d *dialer) Dial(network, address string) (net.Conn, error) {
	return d.DialContext(d.ctx, network, address)
}

func (d *dialer) DialTimeout(network, address string, _ time.Duration) (net.Conn, error) {
	return d.DialContext(d.ctx, network, address)
}

// firstLook 看一眼对方说的第一句：不是这种数据库的话时，驱动会照头几个字节算出很长的一段，先要那么大一块内存再等着读
type firstLook struct {
	net.Conn
	dial *dialer
	done bool
}

func (c *firstLook) Read(into []byte) (int, error) {
	n, err := c.Conn.Read(into)
	if n > 0 && !c.done {
		c.done = true
		if c.dial.stranger = !c.dial.speaks(into[:n]); c.dial.stranger {
			return 0, io.ErrUnexpectedEOF
		}
	}
	return n, err
}

// encrypted 按 Pod 的地址连，证书上写的是名字，对不上：只加密，不核对是谁
func encrypted() *tls.Config { return &tls.Config{InsecureSkipVerify: true} }

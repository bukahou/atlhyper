// retry.go 单独一句写撞成死锁被退回时，当场再来一次。
//
// 「数过没到上限才写」「还没有才写」这类一句话的写，两个同时来时各锁住读过的那一段、又都要往里写，MySQL 退回其中一个（1213）。
// 退回的那一句什么都没写进去，再来一次读到的是对方写完之后的样子。SQLite 同一时刻只有一个写，没有这回事，所以仓库层不管，在这里收掉。
// 事务里的不在这里重来：死锁退回的是整个事务，前面几句也没了，只能由开事务的那一处从头做
package mysql

import (
	"context"
	"database/sql/driver"
	"errors"
	"math/rand/v2"
	"time"
)

const (
	statementTries = 30
	retryPause     = 5 * time.Millisecond // 第几次就最多等几倍，随机取：一起撞的不会再一起来
)

// serverConn、serverStatement 驱动的连接与语句做得到的：包起来之后一样也不能少
type serverConn interface {
	driver.Conn
	driver.Pinger
	driver.ConnBeginTx
	driver.ConnPrepareContext
	driver.ExecerContext
	driver.QueryerContext
	driver.NamedValueChecker
	driver.SessionResetter
	driver.Validator
}

type serverStatement interface {
	driver.Stmt
	driver.StmtExecContext
	driver.StmtQueryContext
	driver.NamedValueChecker
}

var errDriverChanged = errors.New("MySQL 的驱动换了样子，包不起来")

type retryingConnector struct{ driver.Connector }

func (c retryingConnector) Connect(ctx context.Context) (driver.Conn, error) {
	opened, err := c.Connector.Connect(ctx)
	if err != nil {
		return nil, err
	}
	conn, ok := opened.(serverConn)
	if !ok {
		_ = opened.Close()
		return nil, errDriverChanged
	}
	return &retryingConn{serverConn: conn}, nil
}

// retryingConn 一条连接。同一时刻只有一处在用（database/sql 保证），inTransaction 不用加锁
type retryingConn struct {
	serverConn
	inTransaction bool
}

func (c *retryingConn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	tx, err := c.serverConn.BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	c.inTransaction = true
	return &retryingTx{tx, c}, nil
}

func (c *retryingConn) PrepareContext(ctx context.Context, query string) (driver.Stmt, error) {
	prepared, err := c.serverConn.PrepareContext(ctx, query)
	if err != nil {
		return nil, err
	}
	statement, ok := prepared.(serverStatement)
	if !ok {
		_ = prepared.Close()
		return nil, errDriverChanged
	}
	return &retryingStatement{statement, c}, nil
}

func (c *retryingConn) ExecContext(ctx context.Context, query string, args []driver.NamedValue) (driver.Result, error) {
	return c.exec(ctx, func() (driver.Result, error) { return c.serverConn.ExecContext(ctx, query, args) })
}

func (c *retryingConn) exec(ctx context.Context, once func() (driver.Result, error)) (driver.Result, error) {
	for try := 1; ; try++ {
		result, err := once()
		if c.inTransaction || try == statementTries || !rolledBack(err) {
			return result, err
		}
		select {
		case <-ctx.Done():
			return nil, err
		case <-time.After(rand.N(time.Duration(try) * retryPause)):
		}
	}
}

// rolledBack 与别的写撞上、这一句已经整个退回。等锁等到超时的不算：已经等了很久
func rolledBack(err error) bool {
	return isLockTimeout(err) && errorNumber(err) != errLockWaitTimeout
}

type retryingTx struct {
	driver.Tx
	conn *retryingConn
}

func (t *retryingTx) Commit() error {
	t.conn.inTransaction = false
	return t.Tx.Commit()
}

func (t *retryingTx) Rollback() error {
	t.conn.inTransaction = false
	return t.Tx.Rollback()
}

type retryingStatement struct {
	serverStatement
	conn *retryingConn
}

func (s *retryingStatement) ExecContext(ctx context.Context, args []driver.NamedValue) (driver.Result, error) {
	return s.conn.exec(ctx, func() (driver.Result, error) { return s.serverStatement.ExecContext(ctx, args) })
}

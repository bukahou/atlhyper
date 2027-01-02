package mysql

import (
	"context"
	"database/sql/driver"
	"testing"

	mysqldriver "github.com/go-sql-driver/mysql"
)

// scriptedConn 每执行一句，照次序给一个错误码（0 = 成了）；用完之后都成
type scriptedConn struct {
	serverConn
	codes []uint16
	tried int
}

func (c *scriptedConn) ExecContext(context.Context, string, []driver.NamedValue) (driver.Result, error) {
	c.tried++
	if c.tried > len(c.codes) || c.codes[c.tried-1] == 0 {
		return driver.RowsAffected(1), nil
	}
	return nil, &mysqldriver.MySQLError{Number: c.codes[c.tried-1]}
}

func (c *scriptedConn) BeginTx(context.Context, driver.TxOptions) (driver.Tx, error) {
	return noTx{}, nil
}

type noTx struct{}

func (noTx) Commit() error   { return nil }
func (noTx) Rollback() error { return nil }

// 死锁退回的单独一句再来，别的错误、事务里的、一直撞的照原样报；事务结束之后又算单独一句
func TestRetryingConn(t *testing.T) {
	for name, c := range map[string]struct {
		codes         []uint16
		inTransaction bool
		wantTried     int
		wantCode      uint16
	}{
		"一次就成":      {nil, false, 1, 0},
		"撞两次死锁再成":   {[]uint16{errDeadlock, errTiDBWriteConflict}, false, 3, 0},
		"一直撞":       {[]uint16{errDeadlock, errDeadlock, errDeadlock, errDeadlock, errDeadlock, 0}, false, statementTries, errDeadlock},
		"等锁等到超时":    {[]uint16{errLockWaitTimeout}, false, 1, errLockWaitTimeout},
		"唯一约束":      {[]uint16{errDuplicateEntry}, false, 1, errDuplicateEntry},
		"事务里的不单独重来": {[]uint16{errDeadlock}, true, 1, errDeadlock},
	} {
		t.Run(name, func(t *testing.T) {
			server := &scriptedConn{codes: c.codes}
			conn := &retryingConn{serverConn: server}
			tx, err := conn.BeginTx(context.Background(), driver.TxOptions{})
			if err != nil {
				t.Fatal(err)
			}
			if !c.inTransaction {
				_ = tx.Commit()
			}
			if _, err := conn.ExecContext(context.Background(), "", nil); errorNumber(err) != c.wantCode || server.tried != c.wantTried {
				t.Errorf("执行了 %d 次、%v；应是 %d 次、错误码 %d", server.tried, err, c.wantTried, c.wantCode)
			}
		})
	}
}

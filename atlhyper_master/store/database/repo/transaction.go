package repo

import (
	"context"
	"database/sql"
	"errors"
	"math/rand/v2"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

const (
	transactionTries = 10
	retryPause       = 10 * time.Millisecond // 第几次就最多等几倍，随机取：一起撞的不会再一起来
)

// inTransaction 开一个事务做 do，do 返回错误就整个退回；与别的写撞上被数据库退回的从头再做（SQLite 没有这回事，只做一次）。
// do 可能做几次：⛔ 不在里面改外面的东西，要带出去的每次重新赋值
func inTransaction(ctx context.Context, db *sql.DB, do func(tx *sql.Tx) error) error {
	for try := 1; ; try++ {
		err := oneTransaction(ctx, db, do)
		if try == transactionTries || !database.IsRolledBack(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(rand.N(time.Duration(try) * retryPause)):
		}
	}
}

// errNotKept do 说不留
var errNotKept = errors.New("这个事务不留")

// inTransactionWith 与 inTransaction 一样，另带一个结果。do 说不留（keep 为假）时整个退回，不算出错，结果照给
func inTransactionWith[T any](ctx context.Context, db *sql.DB, do func(tx *sql.Tx) (result T, keep bool, err error)) (result T, err error) {
	err = inTransaction(ctx, db, func(tx *sql.Tx) error {
		var keep bool
		var failed error
		if result, keep, failed = do(tx); failed == nil && !keep {
			return errNotKept
		}
		return failed
	})
	if errors.Is(err, errNotKept) {
		err = nil
	}
	return result, err
}

func oneTransaction(ctx context.Context, db *sql.DB, do func(tx *sql.Tx) error) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // 提交过的再退回是空操作
	if err := do(tx); err != nil {
		return err
	}
	return tx.Commit()
}

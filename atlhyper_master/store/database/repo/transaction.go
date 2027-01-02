package repo

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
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

// turn 排队时的一件事。同一件事的几种写都用同一个名字
type turn string

const (
	turnAccountMails       turn = "account_mails"
	turnActionPlans        turn = "action_plans"
	turnAIKeys             turn = "ai_keys"
	turnAdmins             turn = "admins"
	turnAPITokens          turn = "api_tokens"
	turnDisplayNames       turn = "display_names"
	turnEntryComponents    turn = "entry_components"
	turnFirstCluster       turn = "first_cluster"
	turnIncidentOwners     turn = "incident_owners"
	turnMachines           turn = "machines"
	turnMachineSilences    turn = "machine_silences"
	turnMaintenanceWindows turn = "maintenance_windows"
	turnNotifyRules        turn = "notify_rules"
)

// oneAtATime 与 inTransaction 一样，另外同一件事一次只有一个在做：后一个等前一个提交完才往下走，读到的是它写完之后的样子。
// 先看别的行再决定写不写、写什么的都经它（数过没到上限才写、没有别人叫这个名字才改、接着最大的往后排）：
// 只锁着自己写的那一行时，两个人各看各的，会都写进去
func oneAtATime(ctx context.Context, db *sql.DB, turns database.WriteTurnDialect, what turn, do func(tx *sql.Tx) error) error {
	return inTransaction(ctx, db, func(tx *sql.Tx) error {
		if err := takeTurn(ctx, tx, turns, what); err != nil {
			return err
		}
		return do(tx)
	})
}

// oneAtATimeWith 与 oneAtATime 一样，另带一个结果；结果与 keep 见 inTransactionWith
func oneAtATimeWith[T any](ctx context.Context, db *sql.DB, turns database.WriteTurnDialect, what turn, do func(tx *sql.Tx) (result T, keep bool, err error)) (T, error) {
	return inTransactionWith(ctx, db, func(tx *sql.Tx) (result T, keep bool, err error) {
		if err := takeTurn(ctx, tx, turns, what); err != nil {
			return result, false, err
		}
		return do(tx)
	})
}

// execOneAtATime 只有一条带条件的写：排到了再做
func execOneAtATime(ctx context.Context, db *sql.DB, turns database.WriteTurnDialect, what turn, query string, args ...any) (sql.Result, error) {
	return oneAtATimeWith(ctx, db, turns, what, func(tx *sql.Tx) (sql.Result, bool, error) {
		written, err := tx.ExecContext(ctx, query, args...)
		return written, err == nil, err
	})
}

// takeTurn 排到这件事，一直占到 on 这个事务结束。事务由别处开的直接用它，尽量放在最前面：
// 先锁了别的行再来排，会与先排到、再去锁那一行的互相等
func takeTurn(ctx context.Context, on database.Queryer, turns database.WriteTurnDialect, what turn) error {
	query, args := turns.Take(string(what))
	if _, err := on.ExecContext(ctx, query, args...); err != nil {
		return fmt.Errorf("排到 %s: %w", what, err)
	}
	return nil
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

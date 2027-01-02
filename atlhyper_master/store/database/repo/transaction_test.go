package repo

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/store/database"
	"AtlHyper/atlhyper_master/store/database/databasetest"
)

var errRolledBack = errors.New("与别的写撞上，被退回")

// rollingBack 只认得 errRolledBack 的一种数据库：不用真的撞上，也走得到从头再做
type rollingBack struct{ database.Engine }

func (rollingBack) IsRolledBack(err error) bool { return errors.Is(err, errRolledBack) }

func init() { database.RegisterEngine("rolls-back-for-test", rollingBack{}) }

// 被退回的从头再做，前一次写的不留、结果是最后一次的；do 说不留的整个退回，不算出错；总是被退回的做到次数为止，给回那个错误
func TestInTransactionWith(t *testing.T) {
	db, ctx := databasetest.Open(t), context.Background()
	settings := db.Engine.Dialect().Settings()
	write := func(tx *sql.Tx, key string) error {
		query, args := settings.Upsert(&database.Setting{Key: key, Value: "x", UpdatedAt: time.Now()})
		_, err := tx.ExecContext(ctx, query, args...)
		return err
	}
	kept := func(key string) bool {
		query, args := settings.SelectByKey(key)
		_, found, err := queryRow(ctx, db.Conn, settings.ScanRow, query, args...)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	for _, tt := range []struct {
		name              string
		rolledBack        int // 前几次被退回
		keep              bool
		times             int // 一共做几次
		want              error
		firstKept, stayed bool // 第一次写的、最后一次写的留没留下
	}{
		{"一次就成", 0, true, 1, nil, true, true},
		{"被退回两次", 2, true, 3, nil, false, true},
		{"说不留", 0, false, 1, nil, false, false},
		{"总是被退回", transactionTries, true, transactionTries, errRolledBack, false, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			times := 0
			key := func(n int) string { return tt.name + string(rune('a'+n)) }
			got, err := inTransactionWith(ctx, db.Conn, func(tx *sql.Tx) (int, bool, error) {
				times++
				if err := write(tx, key(times)); err != nil {
					return 0, false, err
				}
				if times <= tt.rolledBack {
					return times, false, errRolledBack
				}
				return times, tt.keep, nil
			})
			if got != tt.times || times != tt.times || !errors.Is(err, tt.want) {
				t.Errorf("做了 %d 次、给回 %d、错误 %v，应是 %d 次、%v", times, got, err, tt.times, tt.want)
			}
			if kept(key(1)) != tt.firstKept || kept(key(times)) != tt.stayed {
				t.Errorf("第一次写的留下 %v、最后一次的留下 %v，应是 %v、%v", kept(key(1)), kept(key(times)), tt.firstKept, tt.stayed)
			}
		})
	}
}

package wiring

import (
	"errors"

	"AtlHyper/atlhyper_master/store/database"
)

// OpenRecurrenceJournal 打开主库的复发日志（没有就建），放在哪由主库是哪种数据库定。
// 打不开时记 Error、返回 (nil, nil)：主控照常启动，复发只排在内存里的写入队列（与没有复发日志时一样，停机时没写成就丢）。
// 两种情况返回错误、主控启动失败：日志库比代码新（与主库比代码新一样，旧代码不碰新版本建的表）；
// 文件归别的用户、写不进（改好权限就行，带着它跑等于没有复发日志）
func OpenRecurrenceJournal(db *database.DB) (database.RecurrenceJournal, error) {
	journal, file, err := db.Engine.OpenRecurrenceJournal(db)
	where := []any{"path", file}
	if file == "" {
		where = []any{"in", "主库"}
	}
	if errors.Is(err, database.ErrSchemaNewerThanCode) || errors.Is(err, database.ErrNotWritable) {
		return nil, err
	}
	if err != nil {
		log.Error("复发日志库打不开，复发只排在内存里：主库写锁被占到停机时，没写成的复发重启后补不回", append(where, "err", err)...)
		return nil, nil
	}
	log.Info("复发日志库已打开", where...)
	return journal, nil
}

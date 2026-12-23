package atlhyper_master_v2

import (
	"errors"

	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/sqlite/recurjournal"
)

// openRecurrenceJournal 打开主库旁边的复发日志库（没有就建）。
// 打不开时记 Error、返回 (nil, nil)：主控照常启动，复发只排在内存里的写入队列（与没有复发日志时一样，停机时没写成就丢）。
// 两种情况返回错误、主控启动失败：日志库比代码新（与主库比代码新一样，旧代码不碰新版本建的表）；
// 文件归别的用户、写不进（改好权限就行，带着它跑等于没有复发日志）
func openRecurrenceJournal(mainDBPath string) (database.RecurrenceJournal, error) {
	path := recurjournal.PathBeside(mainDBPath)
	journal, err := recurjournal.OpenRecurrenceJournal(path)
	if errors.Is(err, database.ErrSchemaNewerThanCode) || errors.Is(err, database.ErrNotWritable) {
		return nil, err
	}
	if err != nil {
		log.Error("复发日志库打不开，复发只排在内存里：主库写锁被占到停机时，没写成的复发重启后补不回", "path", path, "err", err)
		return nil, nil
	}
	log.Info("复发日志库已打开", "path", path)
	return journal, nil
}

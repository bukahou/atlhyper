package atlhyper_master_v2

import (
	"AtlHyper/atlhyper_master_v2/database"
	"AtlHyper/atlhyper_master_v2/database/sqlite/recurjournal"
)

// openRecurrenceJournal 打开主库旁边的复发日志库（没有就建）。
// 打不开时记 Error、返回 nil：主控照常启动，复发只排在内存里的写入队列（与没有复发日志时一样，停机时没写成就丢）
func openRecurrenceJournal(mainDBPath string) database.RecurrenceJournal {
	path := recurjournal.PathBeside(mainDBPath)
	journal, err := recurjournal.OpenRecurrenceJournal(path)
	if err != nil {
		log.Error("复发日志库打不开，复发只排在内存里：主库写锁被占到停机时，没写成的复发重启后补不回", "path", path, "err", err)
		return nil
	}
	log.Info("复发日志库已打开", "path", path)
	return journal
}

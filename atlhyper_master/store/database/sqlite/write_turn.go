package sqlite

import "AtlHyper/atlhyper_master/store/database"

type writeTurnDialect struct{}

// WriteTurn 方言没有状态
func (d *Dialect) WriteTurn() database.WriteTurnDialect { return writeTurnDialect{} }

// Take 先占住写锁，一行都不改：一个文件同一时刻只有一个写，占住了别的写就都在等，不分是哪件事。
// 不占的话，先读再写的事务读完之后有别人写进去了，它自己的那一句写直接报「库被锁着」，等也没有用
func (writeTurnDialect) Take(string) (string, []any) {
	return `UPDATE settings SET value = value WHERE 0`, nil
}

var _ database.WriteTurnDialect = writeTurnDialect{}

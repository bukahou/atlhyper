package mysql

import "AtlHyper/atlhyper_master/store/database"

type writeTurnDialect struct{}

// WriteTurn 方言没有状态
func (d *Dialect) WriteTurn() database.WriteTurnDialect { return writeTurnDialect{} }

// Take 一件事一行，改到就锁着它到事务结束。数字每次都变：值没变的那种改法，不一定每种服务端都锁；
// 服务端被设成提交时才核对的（TiDB 的乐观事务），也靠它在提交时认出撞上了
func (writeTurnDialect) Take(what string) (string, []any) {
	return `INSERT INTO write_turns (what, taken) VALUES (?, 1) ON DUPLICATE KEY UPDATE taken = taken + 1`, []any{what}
}

var _ database.WriteTurnDialect = writeTurnDialect{}

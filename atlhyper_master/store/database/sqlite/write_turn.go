package sqlite

import "AtlHyper/atlhyper_master/store/database"

type writeTurnDialect struct{}

// WriteTurn 方言没有状态
func (d *Dialect) WriteTurn() database.WriteTurnDialect { return writeTurnDialect{} }

// Take 不用排：一个文件同一时刻只有一个写
func (writeTurnDialect) Take(string) (string, []any) { return "", nil }

var _ database.WriteTurnDialect = writeTurnDialect{}

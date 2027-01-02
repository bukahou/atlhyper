package mysql

import (
	"errors"

	driver "github.com/go-sql-driver/mysql"
)

// 服务端的错误码。只认码，⛔ 不看文字
const (
	errDatabaseAccessDenied = 1044
	errAccessDenied         = 1045
	errUnknownDatabase      = 1049
	errTableExists          = 1050
	errDuplicateEntry       = 1062
	errTableAccessDenied    = 1142
	errLockWaitTimeout      = 1205
	errDeadlock             = 1213
	errReadOnlyOption       = 1290 // 服务端带着 --read-only 一类的选项
	errRowIsReferenced      = 1451
	errNoReferencedRow      = 1452
	errReadOnlyTransaction  = 1792
	errReadOnlyMode         = 1836

	// TiDB 自己的：都是这一次没写成、库里没有变，再试一次可能就成
	errTiDBLockConflict  = 8002 // SELECT … FOR UPDATE 提交时撞上别的写
	errTiDBCommitRetry   = 8022 // 提交时撞上别的写
	errTiDBSchemaChanged = 8028 // 事务进行中有人改了表结构
	errTiDBWriteConflict = 9007
)

func errorNumber(err error) uint16 {
	var fromServer *driver.MySQLError
	if errors.As(err, &fromServer) {
		return fromServer.Number
	}
	return 0
}

// isLockTimeout 等不到锁、死锁里被退回的那一个、TiDB 的写冲突：都没写进去，稍后重试可能就成
func isLockTimeout(err error) bool {
	switch errorNumber(err) {
	case errLockWaitTimeout, errDeadlock, errTiDBLockConflict, errTiDBCommitRetry, errTiDBSchemaChanged, errTiDBWriteConflict:
		return true
	}
	return false
}

// violatesUnique 唯一约束冲突（主键重复也是它）
func violatesUnique(err error) bool { return errorNumber(err) == errDuplicateEntry }

// violatesForeignKey 外键约束冲突：指向的行不存在，或还被别的行指着
func violatesForeignKey(err error) bool {
	n := errorNumber(err)
	return n == errNoReferencedRow || n == errRowIsReferenced
}

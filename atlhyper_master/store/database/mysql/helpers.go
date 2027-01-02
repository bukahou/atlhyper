package mysql

// 是 MySQL 的保留字、又当了列名的两个：写进语句时要带反引号
const (
	keyColumn     = "`key`"
	triggerColumn = "`trigger`"
)

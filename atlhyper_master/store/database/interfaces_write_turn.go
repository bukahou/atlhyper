package database

// WriteTurnDialect 同一件事一次只许一个人做时，排队的那一句怎么写（用它的是仓库层的 oneAtATime）
type WriteTurnDialect interface {
	// Take 占住 what 这件事：事务里执行之后，别的事务执行同一句要等到这个事务结束。同一时刻只有一个写的数据库不用排，返回空串
	Take(what string) (query string, args []any)
}

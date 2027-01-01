package apm

// EmbeddedDatabase 跑在应用进程里的数据库（OpenTelemetry 的 db.system 取值，新旧两种写法）：没报地址时就是它自己进程里的那一个
func EmbeddedDatabase(system string) bool {
	switch system {
	case "h2", "h2database", "hsqldb", "derby", "sqlite":
		return true
	}
	return false
}

package model

import "strings"

// databaseMarks 数据库与缓存的图标里写什么；没列的写 DB
var databaseMarks = map[string]string{
	"redis": "Rd", "valkey": "Rd", "memcached": "Mc", "elasticsearch": "ES", "opensearch": "OS", "mongodb": "Mg", "clickhouse": "CH",
}

// DatabaseMark 一个数据库（「系统:库名」或系统）的图标里写什么
func DatabaseMark(name string) string {
	system, _, _ := strings.Cut(name, ":")
	if mark := databaseMarks[strings.ToLower(system)]; mark != "" {
		return mark
	}
	return "DB"
}

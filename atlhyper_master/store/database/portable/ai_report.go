// AIReport Dialect 里写法通用的语句
package portable

import "database/sql"

// NullString 将空字符串转为 sql.NullString
func NullString(s string) sql.NullString {
	if s == "" {
		return sql.NullString{}
	}
	return sql.NullString{String: s, Valid: true}
}

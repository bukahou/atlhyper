// 通知各表共用的列编解码：集合按 JSON 存（时间列见 stamp_columns.go）
package portable

import (
	"database/sql"
	"encoding/json"

	"AtlHyper/atlhyper_master/store/database"
)

func (Dialect) NotifyRule() database.NotifyRuleDialect { return &notifyRuleDialect{} }

func (Dialect) NotifySilence() database.NotifySilenceDialect { return &notifySilenceDialect{} }

// nullableInt 可空整数 → 列值
func nullableInt(value *int) any {
	if value == nil {
		return nil
	}
	return *value
}

// parseNullableInt 可空列 → 整数指针
func parseNullableInt(column sql.NullInt64) *int {
	if !column.Valid {
		return nil
	}
	value := int(column.Int64)
	return &value
}

// EncodeJSON 集合 → 列值。这里的入参只有字符串 / 整数的切片与 map，编码不会失败
func EncodeJSON(value any) string {
	encoded, err := json.Marshal(value)
	if err != nil {
		return "null"
	}
	return string(encoded)
}

// pageClause 分页子句；limit ≤ 0 表示不分页
func pageClause(limit, offset int) (string, []any) {
	if limit <= 0 {
		return "", nil
	}
	if offset < 0 {
		offset = 0
	}
	return " LIMIT ? OFFSET ?", []any{limit, offset}
}

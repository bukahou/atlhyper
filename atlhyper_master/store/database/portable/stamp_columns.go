// 时间列的写与读，各张表共用。一列按哪一种存由表结构定：必有的、没有时写 NULL 的、没有时写空串的
package portable

import (
	"database/sql"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// UTCStamp 时间 → 列值
func UTCStamp(at time.Time) string { return database.Stamp(at) }

// NullableStamp 可空时间 → 列值；nil 写 NULL
func NullableStamp(at *time.Time) any {
	if at == nil {
		return nil
	}
	return UTCStamp(*at)
}

// OptionalStamp 可空时间 → 列值；零值写空串
func OptionalStamp(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return UTCStamp(at)
}

// ParseStamp 列值 → 时间；解析不了时返回零值
func ParseStamp(text string) time.Time {
	at, _ := time.Parse(time.RFC3339, text)
	return at
}

// ParseNullableStamp 可空列 → 时间指针；NULL、空串、解析不了都是 nil
func ParseNullableStamp(column sql.NullString) *time.Time {
	if !column.Valid || column.String == "" {
		return nil
	}
	at, err := time.Parse(time.RFC3339, column.String)
	if err != nil {
		return nil
	}
	return &at
}

// ParseOptionalStamp 列值 → 时间；空串是零值，解析不了报错
func ParseOptionalStamp(text string) (time.Time, error) {
	if text == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339, text)
}

// ParseRequiredStamp 必有的时间列 → 时间；空串与解析不了都报错，which 写明是哪张表的哪一列
func ParseRequiredStamp(which, text string) (time.Time, error) {
	at, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return at, fmt.Errorf("%s %q: %w", which, text, err)
	}
	return at, nil
}

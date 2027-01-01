// 时间列的写与读，各张表共用。一列按哪一种存由表结构定：必有的、没有时写 NULL 的、没有时写空串的
package sqlite

import (
	"database/sql"
	"fmt"
	"time"

	"AtlHyper/atlhyper_master/store/database"
)

// utcStamp 时间 → 列值
func utcStamp(at time.Time) string { return database.Stamp(at) }

// nullableStamp 可空时间 → 列值；nil 写 NULL
func nullableStamp(at *time.Time) any {
	if at == nil {
		return nil
	}
	return utcStamp(*at)
}

// optionalStamp 可空时间 → 列值；零值写空串
func optionalStamp(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return utcStamp(at)
}

// parseStamp 列值 → 时间；解析不了时返回零值
func parseStamp(text string) time.Time {
	at, _ := time.Parse(time.RFC3339, text)
	return at
}

// parseNullableStamp 可空列 → 时间指针；NULL、空串、解析不了都是 nil
func parseNullableStamp(column sql.NullString) *time.Time {
	if !column.Valid || column.String == "" {
		return nil
	}
	at, err := time.Parse(time.RFC3339, column.String)
	if err != nil {
		return nil
	}
	return &at
}

// parseOptionalStamp 列值 → 时间；空串是零值，解析不了报错
func parseOptionalStamp(text string) (time.Time, error) {
	if text == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339, text)
}

// parseRequiredStamp 必有的时间列 → 时间；空串与解析不了都报错，which 写明是哪张表的哪一列
func parseRequiredStamp(which, text string) (time.Time, error) {
	at, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return at, fmt.Errorf("%s %q: %w", which, text, err)
	}
	return at, nil
}

package portable

import (
	"database/sql"
	"strings"
	"testing"
	"time"
)

// 写：同一个时刻在三种列里各是什么；秒以下不留，一律换成 UTC
func TestStampColumns_Write(t *testing.T) {
	jst := time.FixedZone("JST", 9*3600)
	for name, c := range map[string]struct {
		at       time.Time
		stamp    string
		optional string
	}{
		"UTC":     {time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), "2026-01-02T03:04:05Z", "2026-01-02T03:04:05Z"},
		"带毫秒":     {time.Date(2026, 1, 2, 3, 4, 5, 678e6, time.UTC), "2026-01-02T03:04:05Z", "2026-01-02T03:04:05Z"},
		"别的时区":    {time.Date(2026, 1, 2, 12, 4, 5, 0, jst), "2026-01-02T03:04:05Z", "2026-01-02T03:04:05Z"},
		"零值":      {time.Time{}, "0001-01-01T00:00:00Z", ""},
		"别的时区的零值": {time.Time{}.In(jst), "0001-01-01T00:00:00Z", ""},
	} {
		if got := UTCStamp(c.at); got != c.stamp {
			t.Errorf("%s utcStamp：%q", name, got)
		}
		if got := NullableStamp(&c.at); got != c.stamp {
			t.Errorf("%s nullableStamp：%v", name, got)
		}
		if got := OptionalStamp(c.at); got != c.optional {
			t.Errorf("%s optionalStamp：%q", name, got)
		}
	}
	if got := NullableStamp(nil); got != nil {
		t.Errorf("nil 写成 %v，应是 NULL", got)
	}
}

// 读：空串、带毫秒的、没有时区的、读不出来的，各种读法不一样的地方在这里写明，不能互换
func TestStampColumns_Read(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	for text, c := range map[string]struct {
		want         time.Time // 读不出来是零值
		empty, valid bool
	}{
		"2026-01-02T03:04:05Z":      {want: at, valid: true},
		"2026-01-02T03:04:05.678Z":  {want: at.Add(678 * time.Millisecond), valid: true},
		"2026-01-02T12:04:05+09:00": {want: at, valid: true},
		"":                          {empty: true},
		"2026-01-02T03:04:05":       {},
		"2026-01-02 03:04:05":       {},
		"昨天":                        {},
	} {
		if got := ParseStamp(text); !got.Equal(c.want) {
			t.Errorf("ParseStamp(%q)：%v", text, got)
		}
		if got := ParseNullableStamp(sql.NullString{String: text, Valid: true}); (got != nil) != c.valid || (got != nil && !got.Equal(c.want)) {
			t.Errorf("ParseNullableStamp(%q)：%v", text, got)
		}
		if got, err := ParseOptionalStamp(text); !got.Equal(c.want) || (err == nil) != (c.valid || c.empty) {
			t.Errorf("ParseOptionalStamp(%q)：%v %v", text, got, err)
		}
		got, err := ParseRequiredStamp("hour_stats 的 hour", text)
		if !got.Equal(c.want) || (err == nil) != c.valid {
			t.Errorf("ParseRequiredStamp(%q)：%v %v", text, got, err)
		}
		if err != nil && !strings.HasPrefix(err.Error(), `hour_stats 的 hour "`+text+`": `) {
			t.Errorf("没写明是哪一列、存的是什么：%v", err)
		}
		if got, err := parseValidityStamp(sql.NullString{String: text, Valid: true}, "expires_at"); (got != nil) != c.valid || (err == nil) != c.valid {
			t.Errorf("parseValidityStamp(%q)：%v %v", text, got, err)
		}
	}
	if got := ParseNullableStamp(sql.NullString{}); got != nil {
		t.Errorf("NULL 读成 %v", got)
	}
}

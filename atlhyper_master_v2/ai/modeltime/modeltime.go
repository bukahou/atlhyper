// Package modeltime 交给模型的时刻怎么写：一律换到同一个显示时区、带数字偏移（如 2026-12-07T22:10:14+09:00）。
// 库里照旧存 UTC，只在交给模型这个出口换算；换算只在 In 一处，上下文、工具返回、重新调查的说明都经这里。
// 模型不必、也不该自己换算时区或做时刻相减：时长与相对时间由后端算好写进去
package modeltime

import (
	"regexp"
	"strings"
	"time"
)

const (
	layout     = "2006-01-02T15:04:05-07:00"
	layoutNano = "2006-01-02T15:04:05.999999999-07:00"
)

// rfc3339 文字里的 RFC 3339 时刻（JSON 字段值与话里的都算；只认带时区的完整写法，不带时区的认不出时区，不动）
var rfc3339 = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}(\.\d+)?(Z|[+-]\d{2}:\d{2})`)

// In 换到显示时区（只换写法，时刻不变）；loc 为 nil 按 UTC
func In(t time.Time, loc *time.Location) time.Time {
	if loc == nil {
		loc = time.UTC
	}
	return t.In(loc)
}

// Stamp 一个时刻交给模型的写法：显示时区、带数字偏移（UTC 也写 +00:00，不写 Z）；零值为空串
func Stamp(t time.Time, loc *time.Location) string {
	if t.IsZero() {
		return ""
	}
	return In(t, loc).Format(layout)
}

// Localize 一段交给模型的文字（工具返回的 JSON 或话）里的 RFC 3339 时刻都换到显示时区；小数秒照留。换过的再换一次不变
func Localize(text string, loc *time.Location) string {
	return rfc3339.ReplaceAllStringFunc(text, func(s string) string {
		t, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			return s
		}
		if strings.Contains(s, ".") {
			return In(t, loc).Format(layoutNano)
		}
		return In(t, loc).Format(layout)
	})
}

// ZoneNote 时区的说明：名字 + 那一刻的偏移（如「Asia/Tokyo（UTC+09:00）」）；loc 为 nil 按 UTC
func ZoneNote(loc *time.Location, at time.Time) string {
	local := In(at, loc)
	return local.Location().String() + "（UTC" + local.Format("-07:00") + "）"
}

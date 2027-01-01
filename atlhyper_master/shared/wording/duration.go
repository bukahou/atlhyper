package wording

import (
	"strings"
	"time"
)

// Duration 把时长写成「2 天 1 小时」「1 小时 5 分钟」「5 分钟」；最多两段
func (c *Copy) Duration(d time.Duration) string {
	m := &c.Message
	if d < time.Minute {
		return m.UnderMinute
	}
	days, hours, minutes := int(d/(24*time.Hour)), int(d/time.Hour)%24, int(d/time.Minute)%60
	type part struct {
		n           int
		alone, then string // 只有这一段时、还有别的段时的写法
	}
	var parts []part
	if days > 0 {
		parts = append(parts, part{days, m.Day, m.DayThen})
	}
	if hours > 0 {
		parts = append(parts, part{hours, m.Hour, m.HourThen})
	}
	if minutes > 0 && days == 0 {
		parts = append(parts, part{minutes, m.Minute, m.MinuteThen})
	}
	texts := make([]string, len(parts))
	for i, p := range parts {
		if texts[i] = Fill(p.then, "n", p.n); len(parts) == 1 {
			texts[i] = Fill(p.alone, "n", p.n)
		}
	}
	return strings.Join(texts, " ")
}

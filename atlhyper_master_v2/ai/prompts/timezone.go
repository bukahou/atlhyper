package prompts

import (
	"fmt"
	"time"
)

// AskerTimeZone 附在这一次用户消息后面的一行：提问时的现在时刻（按提问人设备的时区写好）、时区名与 UTC 偏移
// （工具返回的时间是 UTC，按它换算；「最近 24 小时」从这个时刻往前算）。
// 放在消息里而不是系统提示词：系统提示词要逐字稳定，每次提问的时刻与设备的时区都不同
func AskerTimeZone(loc *time.Location, now time.Time) string {
	local := now.In(loc)
	_, offset := local.Zone()
	sign := "+"
	if offset < 0 {
		sign, offset = "-", -offset
	}
	return fmt.Sprintf("\n\n[提问时] 现在是 %s，时区 %s（UTC%s%02d:%02d）：回答里的时间按这个时区写，写作「%s」这样，不写成别的时区名。",
		local.Format("2006-01-02 15:04"), loc.String(), sign, offset/3600, offset%3600/60, local.Format("01-02 15:04"))
}

// replyLanguages 界面语言 → 回答用的语言（认不出的不写，模型按用户使用的语言回答）
var replyLanguages = map[string]string{"zh": "中文", "ja": "日本語"}

// AskerLine 附在这一次用户消息后面的提问时信息：现在的时刻与时区（没有设备时区时按 UTC 写明），以及回答用的语言（跟提问人的界面语言）。
// 放在消息里：系统提示词逐字稳定，时刻、时区与界面语言每次提问都可能不同
func AskerLine(loc *time.Location, now time.Time, language string) string {
	if loc == nil {
		loc = time.UTC
	}
	line := AskerTimeZone(loc, now)
	if name, ok := replyLanguages[language]; ok {
		line += "回答用" + name + "写（提问人的界面语言）。"
	}
	return line
}

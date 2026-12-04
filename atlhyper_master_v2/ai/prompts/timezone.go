package prompts

import (
	"fmt"
	"time"
)

// AskerTimeZone 附在这一次用户消息后面的一行：提问人设备的时区与现在的 UTC 偏移（工具返回的时间是 UTC，按它换算）。
// 放在消息里而不是系统提示词：系统提示词要逐字稳定，每次提问可能来自不同时区的设备
func AskerTimeZone(loc *time.Location, now time.Time) string {
	_, offset := now.In(loc).Zone()
	sign := "+"
	if offset < 0 {
		sign, offset = "-", -offset
	}
	return fmt.Sprintf("\n\n[提问人的时区] %s（现在是 UTC%s%02d:%02d）：回答里的时间按这个时区写。", loc.String(), sign, offset/3600, offset%3600/60)
}

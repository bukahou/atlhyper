// background_schedule.go 自动调查的时段与最低严重度。

package investigation

import (
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/severity"
	"AtlHyper/atlhyper_master/store/database"
	"time"
)

// isWithinSchedule 检查当前时间是否在定时窗口内（HH:MM 格式，支持跨午夜）
// now 要先换到运维时区：窗口是人按墙上时间填的
func isWithinSchedule(startTime, endTime string, now time.Time) bool {
	if startTime == "" || endTime == "" {
		return true // 未设置窗口时视为始终有效
	}
	nowMinutes := now.Hour()*60 + now.Minute()

	startMinutes := parseHHMM(startTime)
	endMinutes := parseHHMM(endTime)
	if startMinutes < 0 || endMinutes < 0 {
		return true // 格式错误时视为始终有效
	}

	if startMinutes <= endMinutes {
		// 不跨午夜：09:00 ~ 18:00
		return nowMinutes >= startMinutes && nowMinutes < endMinutes
	}
	// 跨午夜：22:00 ~ 06:00
	return nowMinutes >= startMinutes || nowMinutes < endMinutes
}

// parseHHMM 解析 "HH:MM" 格式为分钟数，失败返回 -1
func parseHHMM(s string) int {
	t, err := time.Parse("15:04", s)
	if err != nil {
		return -1
	}
	return t.Hour()*60 + t.Minute()
}

// meetsMinSeverity 检查事件严重度是否达到最低阈值
func meetsMinSeverity(incidentSeverity, minSeverity string) bool {
	return severity.AtLeast(incidentSeverity, minSeverity)
}

// reaches 这次触发到没到最低严重度
func (evt triggerEvent) reaches(minSeverity string) bool {
	return meetsMinSeverity(evt.Severity, minSeverity) || evt.NewVersionDown && meetsMinSeverity(severity.High, minSeverity)
}

// newVersionDown 库里记着的这起事件，坏的只是没起来的新版本（重启后接着定的触发用）
func newVersionDown(inc *database.AIOpsIncident) bool {
	latest := aiops.ParseHappenedRecord(inc.HappenedJSON).Latest
	return latest != nil && latest.Serving != nil && latest.Serving.NewVersionDown
}

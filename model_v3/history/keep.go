package history

import "time"

// 更长的历史留多久：能往前看多远。页面的时间范围、说明里写的天数与清理都从这里来，⛔ 不在别处另写一份
const (
	KeepHours = 90 * 24 * time.Hour  // 按整点小时的
	KeepDays  = 365 * 24 * time.Hour // 按天的

	// HourlySpan 看多长以内按小时给：再长就按天，一张图几百个点看不清
	HourlySpan = 14 * 24 * time.Hour
)

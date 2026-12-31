package repository

import (
	"context"
	"time"

	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/history"
	"AtlHyper/model_v3/slo"
)

// HistoryHoursRepository 各台机器、各后端按整点小时的统计：主控存成更长的历史。background 为真时没有人在等
type HistoryHoursRepository interface {
	// MachineHours 各台机器；cut 为真表示行数到了上限
	MachineHours(ctx context.Context, r command.HourRange, background bool) (hours []history.MachineHour, cut bool, err error)
	// SiteHours 各后端从入口收到的请求（没扣探测）
	SiteHours(ctx context.Context, r command.HourRange) ([]slo.SLOHistoryPoint, error)
	// MachineCounts / SiteCounts 每个整点有多少份读数
	MachineCounts(ctx context.Context, r command.HourRange) ([]history.HourCount, error)
	SiteCounts(ctx context.Context, r command.HourRange) ([]history.HourCount, error)
}

// ProbeSlotCounter 一段时间里按格数自己探测了几次、各多久（按小时存网址的历史时扣掉它们）
type ProbeSlotCounter interface {
	ResponsesInRange(ctx context.Context, rng ProbeRange, bucket time.Duration) (map[ProbeSlot]ProbeResponses, error)
	DurationsInRange(ctx context.Context, rng ProbeRange, bounds []float64, bucket time.Duration) (map[ProbeSlot]ProbeDurations, error)
}

package model

import "time"

// DataWindow 一块数据取的是哪段时间（页面照写，⛔ 不在前端另写一份）。
// Minutes 是长度（分钟），0 = 一个时刻的读数（「现在」）；From / To 是起止（UTC、秒精度）
type DataWindow struct {
	Minutes int       `json:"minutes"`
	From    time.Time `json:"from"`
	To      time.Time `json:"to"`
}

// WindowBetween from 到 to 这一段
func WindowBetween(from, to time.Time) DataWindow {
	from, to = from.UTC().Truncate(time.Second), to.UTC().Truncate(time.Second)
	return DataWindow{Minutes: int(to.Sub(from).Round(time.Minute) / time.Minute), From: from, To: to}
}

// WindowLast 截止 to 的最近 minutes 分钟
func WindowLast(minutes int, to time.Time) DataWindow {
	return WindowBetween(to.Add(-time.Duration(minutes)*time.Minute), to)
}

// WindowAt 一个时刻的读数
func WindowAt(at time.Time) DataWindow { return WindowBetween(at, at) }

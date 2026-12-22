package model

import "time"

// RecentTerminationWindow 容器上一次结束在这段时间内才算近期的事：资源抽屉里内存超限被终止标红、
// 基础设施页与节点结论点名「在重启」的 Pod、总览简报与事件详情影响一栏的成员重启都按它。上一次结束的原因与累计重启次数
// 会一直留在容器状态里，直到下一次结束，所以要先按上一次结束的时刻核对（cluster.Pod.RecentRestart）
const RecentTerminationWindow = 24 * time.Hour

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

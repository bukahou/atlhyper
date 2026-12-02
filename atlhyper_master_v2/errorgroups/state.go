package errorgroups

import (
	"time"

	"AtlHyper/atlhyper_master_v2/model"
)

// stateInput 判一种错误的状态要的东西
type stateInput struct {
	windowFrom time.Time
	firstSeen  time.Time // 库里的第一次；库里还没有时是这段时间里的第一次
	// 最近一回什么时候开始、一共几回（库里的；还没记过时为零值 / 0）
	latestEpisodeStart time.Time
	episodes           int
	count              int64 // 这段时间的次数
	baselineCount      int64 // 过去 baselineDays 天同一时段的次数之和
	baselineDays       int   // 0 = 这段时间不比同一时段
	known              bool
}

// stateOf 先后：新出现 > 又出现 > 变多 > 已知 > 持续。
// 新出现与又出现本身就是要看的变化；标了已知的再变多时照样提醒
func stateOf(in stateInput) string {
	switch {
	case !in.firstSeen.Before(in.windowFrom):
		return model.ErrorStateNew
	case in.episodes > 1 && !in.latestEpisodeStart.Before(in.windowFrom):
		return model.ErrorStateBack
	case rising(in.count, in.baselineCount, observedBaselineDays(in)):
		return model.ErrorStateRising
	case in.known:
		return model.ErrorStateKnown
	}
	return model.ErrorStateOngoing
}

// observedBaselineDays 过去同一时段里，这种错误已经存在的那几天：第一次出现在 2 天前，就只有 2 天可比（不按 baselineDays 平均，否则刚出现、次数平稳的会被标成变多）
func observedBaselineDays(in stateInput) int {
	if in.baselineDays <= 0 || in.firstSeen.IsZero() {
		return 0
	}
	days := int(in.windowFrom.Sub(in.firstSeen) / (24 * time.Hour))
	return max(0, min(days, in.baselineDays))
}

// rising 次数 ≥ 过去同一时段平均的 ErrorRisingFactor 倍。过去同一时段一次都没有时不判（没有可比的基数）
func rising(count, baseline int64, days int) bool {
	if days <= 0 || baseline <= 0 {
		return false
	}
	avg := float64(baseline) / float64(days)
	return float64(count) >= model.ErrorRisingFactor*avg
}

// isFresh 新出现或又出现（图上单独一种颜色）
func isFresh(state string) bool {
	return state == model.ErrorStateNew || state == model.ErrorStateBack
}

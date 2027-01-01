package sqlpart

import "time"

// sinceInterval 将 time.Duration 转换为 ClickHouse INTERVAL 秒数
func SinceSeconds(since time.Duration) int64 {
	s := int64(since.Seconds())
	if s <= 0 {
		s = 300 // 默认 5 分钟
	}
	if max := int64(maxQueryWindow.Seconds()); s > max {
		s = max
	}
	return s
}

// maxQueryWindow 相对时间窗的上限（与 Master 侧一致的 30 天）：执行方自己守门，
// ClickHouse 由 dev / prod 共用，不能让一条指令扫几年的数据
const maxQueryWindow = 30 * 24 * time.Hour

// HistoryIntervalSec 节点历史每格多长：≤6h 1 分钟（最多 360 格），≤24h 5 分钟（288 格），更长 15 分钟
func HistoryIntervalSec(since time.Duration) int {
	switch {
	case since > 24*time.Hour:
		return 900
	case since > 6*time.Hour:
		return 300
	}
	return 60
}

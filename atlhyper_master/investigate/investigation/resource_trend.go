// atlhyper_master_v2/aiops/enricher/resource_trend.go
// 一条曲线的走势摘要：起止、最低 / 最高与时刻、是持续下降还是平稳（后端算好，模型直接引用，不自己算）
package investigation

import "time"

// 走势的口径（百分比曲线按百分点；字节曲线按最高值的比例）
const (
	// trendMinDelta 起止至少差这么多才算「持续」上升 / 下降
	trendMinDeltaPct = 3.0
	// trendFlatRange 最高与最低差不到这么多算「基本平稳」
	trendFlatRangePct = 5.0
	// trendMaxReverse 反方向的步数不超过总步数的这个比例才算「持续」
	trendMaxReverse = 0.2
	// 字节曲线：起止差至少是最高值的 5%、高低差不到最高值的 10% 算平稳
	trendMinDeltaRatio  = 0.05
	trendFlatRangeRatio = 0.10
)

// 走势的说法
const (
	trendFalling = "持续下降"
	trendRising  = "持续上升"
	trendFlat    = "基本平稳"
	trendMixed   = "有升有降"
)

type trendPoint struct {
	at time.Time
	v  float64
}

type trendSummary struct {
	first, last, min, max         float64
	firstAt, lastAt, minAt, maxAt time.Time
	points                        int
	trend                         string
}

// summarizeTrend 百分比曲线（按时间排好的点，至少一个）
func summarizeTrend(pts []trendPoint) trendSummary {
	return summarizeWith(pts, trendMinDeltaPct, trendFlatRangePct)
}

// summarizeBytesTrend 字节曲线：门槛按最高值的比例
func summarizeBytesTrend(pts []trendPoint) trendSummary {
	s := summarizeWith(pts, 0, 0)
	return summarizeWith(pts, s.max*trendMinDeltaRatio, s.max*trendFlatRangeRatio)
}

func summarizeWith(pts []trendPoint, minDelta, flatRange float64) trendSummary {
	s := trendSummary{points: len(pts)}
	if len(pts) == 0 {
		return s
	}
	s.first, s.firstAt = pts[0].v, pts[0].at
	s.last, s.lastAt = pts[len(pts)-1].v, pts[len(pts)-1].at
	s.min, s.minAt, s.max, s.maxAt = s.first, s.firstAt, s.first, s.firstAt
	ups, downs := 0, 0
	for i, p := range pts {
		if p.v < s.min {
			s.min, s.minAt = p.v, p.at
		}
		if p.v > s.max {
			s.max, s.maxAt = p.v, p.at
		}
		if i > 0 {
			switch d := p.v - pts[i-1].v; {
			case d > 0:
				ups++
			case d < 0:
				downs++
			}
		}
	}
	steps := float64(len(pts) - 1)
	delta := s.last - s.first
	switch {
	case s.max-s.min < flatRange || len(pts) < 2:
		s.trend = trendFlat
	case delta <= -minDelta && float64(ups) <= steps*trendMaxReverse:
		s.trend = trendFalling
	case delta >= minDelta && float64(downs) <= steps*trendMaxReverse:
		s.trend = trendRising
	default:
		s.trend = trendMixed
	}
	return s
}

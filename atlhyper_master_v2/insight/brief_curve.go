package insight

import (
	"time"

	"AtlHyper/atlhyper_master_v2/model"
)

// minuteGrid 曲线的时间轴：有入口数据时用它的分钟，否则是到现在为止的 60 分钟
func minuteGrid(sig *model.OverviewSignals, now time.Time) []time.Time {
	if len(sig.Minutes) > 0 {
		return sig.Minutes
	}
	end := now.UTC().Truncate(time.Minute)
	grid := make([]time.Time, kpiMinutes)
	for i := range grid {
		grid[i] = end.Add(-time.Duration(kpiMinutes-1-i) * time.Minute)
	}
	return grid
}

// curveOf 对外 P95 最近 1 小时：曲线、多在的范围、明显高出去的一处、这一小时里的发布（releases 为 nil = 没读到）
func curveOf(sig *model.OverviewSignals, grid []time.Time, releases *model.ChangeRowsResponse) model.BriefCurve {
	out := model.BriefCurve{Window: model.WindowBetween(grid[0], grid[len(grid)-1].Add(time.Minute)), // 每格是一分钟的开始，最后一格算到它的末尾
		Minutes: make([]string, len(grid)), P95Ms: sig.P95Ms, Releases: []model.BriefRelease{}}
	for i, m := range grid {
		out.Minutes[i] = m.Format(time.RFC3339)
	}
	if len(out.P95Ms) != len(grid) {
		out.P95Ms = make([]*float64, len(grid))
	}
	if low, high, ok := hourRange(out.P95Ms); ok {
		out.Usual = &model.BriefRange{LowMs: low, HighMs: high}
		out.Peak = peakOf(out.P95Ms, out.Minutes, high)
	}
	if releases != nil {
		for _, r := range releases.Rows {
			name := ""
			if r.Release != nil {
				name = r.Release.App
			} else if len(r.Items) > 0 {
				name = r.Items[0].Entity.Name
			}
			out.Releases = append(out.Releases, model.BriefRelease{At: r.At, Name: name})
		}
	}
	return out
}

// peakOf 最高的那一处：比范围的上沿高出 kpiPulledFactor 倍才算，往两边数到回到范围里为止
func peakOf(series []*float64, minutes []string, high float64) *model.BriefPeak {
	top := -1
	for i, v := range series {
		if v != nil && (top < 0 || *v > *series[top]) {
			top = i
		}
	}
	if top < 0 || *series[top] <= high*kpiPulledFactor {
		return nil
	}
	over := func(i int) bool { return series[i] != nil && *series[i] > high*kpiSlack }
	from, to := top, top
	for from > 0 && over(from-1) {
		from--
	}
	for to < len(series)-1 && over(to+1) {
		to++
	}
	return &model.BriefPeak{At: minutes[top], Ms: *series[top], Minutes: to - from + 1, Back: to < len(series)-1}
}

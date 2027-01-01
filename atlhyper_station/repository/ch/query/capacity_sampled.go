package query

import (
	"slices"
	"time"

	"AtlHyper/model_v3/metrics"
)

// 容器用量里「有读数的整点小时」的整理：查询交回小时号（Unix 秒 / 3600），这里收成连续的几段交给 Master

// usageMaxHours 一组最多交回几个小时号：窗口跨的整点小时数（首尾各可能是半个小时）
func usageMaxHours(since time.Duration) int {
	return int(since/time.Hour) + 2
}

// HourSpans 小时号（Unix 秒 / 3600，无序、可重复）→ 连续的几段 [From, To)
func HourSpans(hours []uint64) []metrics.HourSpan {
	sorted := slices.Clone(hours)
	slices.Sort(sorted)
	sorted = slices.Compact(sorted)
	out := []metrics.HourSpan{}
	at := func(h uint64) string { return time.Unix(int64(h)*3600, 0).UTC().Format(time.RFC3339) }
	for i := 0; i < len(sorted); {
		j := i
		for j+1 < len(sorted) && sorted[j+1] == sorted[j]+1 {
			j++
		}
		out = append(out, metrics.HourSpan{From: at(sorted[i]), To: at(sorted[j] + 1)})
		i = j + 1
	}
	return out
}

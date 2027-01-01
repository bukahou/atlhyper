package query

import (
	"strings"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/apm"
)

// requestStatsCols 一组请求的可相加的统计（apm.RequestStats 的次序）：次数、出错、时长之和、最短、最长、耗时分布的格号与个数、估计一共几个
func requestStatsCols(failed string) string {
	latency := "sumMap([" + apm.SQLLatencyBucket + "], [toUInt64(1)])"
	return strings.Join([]string{
		"count() AS n", "countIf(" + failed + ") AS errs",
		"toUInt64(sum(Duration)) AS sumNs", "toUInt64(min(Duration)) AS minNs", "toUInt64(max(Duration)) AS maxNs",
		"tupleElement(" + latency + ", 1) AS latencyBuckets", "tupleElement(" + latency + ", 2) AS latencyCounts",
		sqlpart.EstimatedCount("") + " AS estimated",
	}, ",\n\t\t       ")
}

// requestStatsScan requestStatsCols 的扫描目标
type requestStatsScan struct {
	stats   apm.RequestStats
	buckets []uint16
	counts  []uint64
	// estimated 估计一共几个；与收到的一样多时不带
	estimated float64
}

func (s *requestStatsScan) dest() []any {
	return []any{&s.stats.Count, &s.stats.Errors, &s.stats.SumNs, &s.stats.MinNs, &s.stats.MaxNs, &s.buckets, &s.counts, &s.estimated}
}

func (s *requestStatsScan) read() (apm.RequestStats, error) {
	encoded, err := apm.EncodeLatencyCounts(s.buckets, s.counts)
	s.stats.Latency = encoded
	if apm.WeightOf(s.stats.Count, s.estimated) > 0 {
		s.stats.Estimated = apm.RoundTo(s.estimated, 1)
	}
	return s.stats, err
}

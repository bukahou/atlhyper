// minutes.go 一个服务每一分钟自己的请求（不是滚动合计）：主控据此看出从哪一分钟坏起、哪一分钟好了，
// 几分钟的可以相加，要看多长就加多长。

package apm

import (
	"fmt"
	"math"
	"strings"
)

const (
	// MaxMinuteServices 快照里最多几个服务带每分钟的数（按请求数从多到少）；其余的只有 15 分钟合计
	MaxMinuteServices = 500

	// minuteBucketsPerOctave 每分钟的耗时分布分得粗一些：每翻一倍 8 格，一格约 9%
	minuteBucketsPerOctave = 8
	maxMinuteBucket        = 1 + 32*minuteBucketsPerOctave
	// minuteKeyStep 「第几分钟 × 它 + 第几格」合成一个键：一条查询里各分钟的分布一次加完
	minuteKeyStep = 1000
)

// MinuteStats 一个服务一分钟里的请求（服务端的段）
type MinuteStats struct {
	Start  int64  `json:"t"` // 这一分钟从哪一刻起（Unix 秒，集群的钟）
	Count  int64  `json:"n"`
	Errors int64  `json:"e,omitempty"`
	SumNs  uint64 `json:"d"`
	// Latency 耗时分布（EncodeLatencyCounts 的写法，格宽见 minuteBucketsPerOctave）
	Latency []byte `json:"h,omitempty"`
}

// SQLMinuteSums 按分钟分的两组合计（ClickHouse 的写法）：第几分钟 → 失败数、耗时合计；「第几分钟 × 1000 + 第几格」→ 个数。
// failed 是「这一段算不算失败」的条件。与别的汇总写在同一条查询里，不多扫一遍
func SQLMinuteSums(failed string) string {
	const minute = "toUInt64(intDiv(toUnixTimestamp64Nano(Timestamp), 60000000000))"
	bucket := fmt.Sprintf("toUInt64(least(%d, if(Duration < %d, 0, 1 + floor(log2(Duration / %d) * %d))))", maxMinuteBucket, latencyFloorNs, latencyFloorNs, minuteBucketsPerOctave)
	sums := "sumMap([" + minute + "], [toUInt64(" + failed + ")], [toUInt64(Duration)])"
	latency := fmt.Sprintf("sumMap([%s * %d + %s], [toUInt64(1)])", minute, minuteKeyStep, bucket)
	return strings.Join([]string{
		"tupleElement(" + sums + ", 1) AS minutes", "tupleElement(" + sums + ", 2) AS minuteErrors", "tupleElement(" + sums + ", 3) AS minuteNs",
		"tupleElement(" + latency + ", 1) AS minuteBuckets", "tupleElement(" + latency + ", 2) AS minuteCounts",
	}, ",\n\t\t       ")
}

// MinuteLatencyKey 一个请求在 SQLMinuteSums 第二组里的键（与那一段 SQL 同一个算法）；at 是它发生的时刻（Unix 秒）
func MinuteLatencyKey(at int64, ns uint64) uint64 {
	bucket := uint64(0)
	if ns >= latencyFloorNs {
		bucket = uint64(min(maxMinuteBucket, 1+math.Floor(math.Log2(float64(ns)/latencyFloorNs)*minuteBucketsPerOctave)))
	}
	return uint64(at/60)*minuteKeyStep + bucket
}

// MinutesFromSums SQLMinuteSums 查出来的五列 → 各分钟的数，从早到晚
func MinutesFromSums(minutes, errs, sumNs, keys, counts []uint64) ([]MinuteStats, error) {
	if len(minutes) != len(errs) || len(minutes) != len(sumNs) || len(keys) != len(counts) {
		return nil, fmt.Errorf("%w：各分钟的几列长短不同", ErrLatencyCounts)
	}
	out, next := make([]MinuteStats, len(minutes)), 0
	for i, m := range minutes {
		one := MinuteStats{Start: int64(m) * 60, Errors: int64(errs[i]), SumNs: sumNs[i]}
		from := next
		var buckets []uint16
		for ; next < len(keys) && keys[next]/minuteKeyStep == m; next++ {
			buckets = append(buckets, uint16(keys[next]%minuteKeyStep))
			one.Count += int64(counts[next])
		}
		encoded, err := EncodeLatencyCounts(buckets, counts[from:next])
		if err != nil {
			return nil, err
		}
		one.Latency = encoded
		out[i] = one
	}
	if next != len(keys) {
		return nil, fmt.Errorf("%w：耗时分布里有对不上的分钟", ErrLatencyCounts)
	}
	return out, nil
}

// MinutesTotal 几分钟合起来
type MinutesTotal struct {
	Count, Errors int64
	sumNs         float64
	latency       LatencyCounts
}

// Add 加进一分钟；耗时分布读不了的只少了分布，个数照算
func (t *MinutesTotal) Add(m MinuteStats) {
	t.Count, t.Errors, t.sumNs = t.Count+m.Count, t.Errors+m.Errors, t.sumNs+float64(m.SumNs)
	t.latency.perOctave = minuteBucketsPerOctave
	_ = t.latency.Add(m.Latency, 0, math.MaxUint64)
}

// SumMinutes 几分钟合起来
func SumMinutes(list []MinuteStats) (t MinutesTotal) {
	for _, m := range list {
		t.Add(m)
	}
	return t
}

// MeanMs 平均耗时（毫秒）；没有请求时为 0
func (t *MinutesTotal) MeanMs() float64 {
	if t.Count == 0 {
		return 0
	}
	return t.sumNs / float64(t.Count) / 1e6
}

// QuantileMs 分位数（毫秒，误差不超过一格）；没有请求时为 0
func (t *MinutesTotal) QuantileMs(q float64) float64 { return t.latency.QuantileMs(q) }

// SlowerThan 比 ms 毫秒慢的有几个（落在同一格里的按比例算）
func (t *MinutesTotal) SlowerThan(ms float64) float64 { return t.latency.CountAbove(ms) }

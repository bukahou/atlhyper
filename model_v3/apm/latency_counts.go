// latency_counts.go 可以相加的耗时分布：每个请求按耗时落进一格，格宽按比例（一格约 2.2%），
// 几段时间的分布逐格相加就是合起来的分布，分位数从格里读（误差不超过一格）。

package apm

import (
	"encoding/binary"
	"errors"
	"fmt"
	"math"
)

const (
	// latencyBucketsPerOctave 耗时每翻一倍分几格：相邻两格的边界相差 2^(1/32) ≈ 2.2%
	latencyBucketsPerOctave = 32
	// latencyFloorNs 短于它（1 微秒）的都进第 0 格
	latencyFloorNs = 1000
	// maxLatencyBucket 收到的格号上限（约 49 天），超过的当数据损坏
	maxLatencyBucket = 1 + 32*latencyBucketsPerOctave
)

// ErrLatencyCounts 编码的分布读不了
var ErrLatencyCounts = errors.New("耗时分布读不了")

// SQLLatencyBucket 一个请求落进第几格（ClickHouse 的写法；格的边界见 latencyBucketLowerNs）
var SQLLatencyBucket = fmt.Sprintf("toUInt16(least(%d, if(Duration < %d, 0, 1 + floor(log2(Duration / %d) * %d))))",
	maxLatencyBucket, latencyFloorNs, latencyFloorNs, latencyBucketsPerOctave)

// latencyBucketLowerNs 第 i 格从多少纳秒开始（含）
func latencyBucketLowerNs(i int) float64 { return bucketLowerNs(i, latencyBucketsPerOctave) }

func bucketLowerNs(i, perOctave int) float64 {
	if i <= 0 {
		return 0
	}
	return latencyFloorNs * math.Exp2(float64(i-1)/float64(perOctave))
}

// LatencyBucketOf 一个耗时落进第几格（与 SQLLatencyBucket 同一个算法）
func LatencyBucketOf(ns uint64) uint16 {
	if ns < latencyFloorNs {
		return 0
	}
	return uint16(min(maxLatencyBucket, 1+math.Floor(math.Log2(float64(ns)/latencyFloorNs)*latencyBucketsPerOctave)))
}

// EncodeLatencyCounts 有请求的几格（格号从小到大）与各格的个数 → 紧凑的写法：每格两个变长整数，格号差与个数
func EncodeLatencyCounts(buckets []uint16, counts []uint64) ([]byte, error) {
	if len(buckets) != len(counts) {
		return nil, fmt.Errorf("%w：%d 格、%d 个数", ErrLatencyCounts, len(buckets), len(counts))
	}
	out := make([]byte, 0, 3*len(buckets))
	prev := uint16(0)
	for i, b := range buckets {
		if b > maxLatencyBucket || (i > 0 && b <= prev) {
			return nil, fmt.Errorf("%w：格号 %d 不按先后或超出范围", ErrLatencyCounts, b)
		}
		out = binary.AppendUvarint(out, uint64(b-prev))
		out = binary.AppendUvarint(out, counts[i])
		prev = b
	}
	return out, nil
}

// Encoded 合起来的分布写回 EncodeLatencyCounts 的写法；没有请求时为空
func (c *LatencyCounts) Encoded() []byte {
	out := make([]byte, 0, 2*len(c.counts))
	prev := 0
	for i, n := range c.counts {
		if n == 0 {
			continue
		}
		bucket := c.first + i
		out = binary.AppendUvarint(binary.AppendUvarint(out, uint64(bucket-prev)), n)
		prev = bucket
	}
	return out
}

// LatencyCounts 合起来的耗时分布。零值可用；min / max 是其中最短、最长的一个（分位数不会超出它们）
type LatencyCounts struct {
	first    int      // counts[0] 是第几格：只留有请求的那一截
	counts   []uint64 // 从 first 起各格的个数
	total    uint64
	min, max uint64
	// perOctave 每翻一倍分几格；0 = latencyBucketsPerOctave
	perOctave int
}

// lowerNs 第 i 格从多少纳秒开始（含）
func (c *LatencyCounts) lowerNs(i int) float64 {
	if c.perOctave > 0 {
		return bucketLowerNs(i, c.perOctave)
	}
	return latencyBucketLowerNs(i)
}

// at 第 bucket 格的计数；不在留着的那一截里时先加长
func (c *LatencyCounts) at(bucket int) *uint64 {
	const slack = latencyBucketsPerOctave // 多留一点，挨着的格子不必一次次加长
	switch {
	case c.counts == nil:
		c.first = max(0, bucket-slack)
		c.counts = make([]uint64, 3*slack)
	case bucket < c.first:
		first := max(0, bucket-slack)
		c.counts = append(make([]uint64, c.first-first), c.counts...)
		c.first = first
	case bucket >= c.first+len(c.counts):
		c.counts = append(c.counts, make([]uint64, bucket-c.first-len(c.counts)+slack)...)
	}
	return &c.counts[bucket-c.first]
}

// Add 把一份编码过的分布加进来；minNs / maxNs 是那一份里最短、最长的耗时
func (c *LatencyCounts) Add(encoded []byte, minNs, maxNs uint64) error {
	if len(encoded) == 0 {
		return nil
	}
	empty := c.total == 0
	bucket := uint64(0)
	for rest := encoded; len(rest) > 0; {
		step, n := binary.Uvarint(rest)
		if n <= 0 {
			return ErrLatencyCounts
		}
		count, m := binary.Uvarint(rest[n:])
		if bucket += step; m <= 0 || bucket > maxLatencyBucket {
			return ErrLatencyCounts
		}
		*c.at(int(bucket)) += count
		c.total += count
		rest = rest[n+m:]
	}
	if empty || minNs < c.min {
		c.min = minNs
	}
	if maxNs > c.max {
		c.max = maxNs
	}
	return nil
}

// QuantileMs 分位数（毫秒）：排在第 q × (个数 − 1) 位的耗时，格内按比例取；没有请求时为 0
func (c *LatencyCounts) QuantileMs(q float64) float64 {
	if c.total == 0 {
		return 0
	}
	rank := q * float64(c.total-1)
	var before uint64
	for i, n := range c.counts {
		if n == 0 || float64(before+n) <= rank {
			before += n
			continue
		}
		lower, upper := c.lowerNs(c.first+i), c.lowerNs(c.first+i+1)
		at := lower + (upper-lower)*min(1, (rank-float64(before)+0.5)/float64(n))
		return min(max(at, float64(c.min)), float64(c.max)) / 1e6
	}
	return float64(c.max) / 1e6
}

// CountAbove 比 ms 毫秒慢的有几个（落在同一格里的按比例算）
func (c *LatencyCounts) CountAbove(ms float64) float64 {
	above, limit := 0.0, ms*1e6
	for i, n := range c.counts {
		if n == 0 {
			continue
		}
		lower, upper := c.lowerNs(c.first+i), c.lowerNs(c.first+i+1)
		above += float64(n) * min(max((upper-limit)/(upper-lower), 0), 1)
	}
	return above
}

// Total 一共几个请求
func (c *LatencyCounts) Total() uint64 { return c.total }

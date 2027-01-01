package apm

// latency_bars.go 把耗时分布画成十几根柱子、从里面读出「最慢的几个」从多少开始。

// LatencyBar 一根柱子：耗时在 [FromMs, ToMs) 里的有几个
type LatencyBar struct {
	FromMs, ToMs float64
	Count        uint64
	// Slow 从 q 分位起的那几根
	Slow bool
}

// Bars 合成最多 most 根柱子，每根宽的比例相同（耗时差几十倍时也看得清快的那一头）。q 分位所在的那一格正好是一根的开头：
// 从它起的都算慢；前面一根都没有时（全都一样快）不分快慢。没有请求时为空
func (c *LatencyCounts) Bars(most int, q float64) []LatencyBar {
	if c.total == 0 || most < 2 {
		return nil
	}
	low, high := c.ends()
	slow := c.bucketAt(q * float64(c.total-1))
	width := 1
	for ceilDiv(slow-low, width)+ceilDiv(high-slow+1, width) > most {
		width++
	}
	var out []LatencyBar
	for at := slow - ceilDiv(slow-low, width)*width; at <= high; at += width {
		bar := LatencyBar{FromMs: c.lowerNs(at) / 1e6, ToMs: c.lowerNs(at+width) / 1e6, Slow: at >= slow && slow > low}
		for i := max(at, low); i < min(at+width, high+1); i++ {
			bar.Count += c.counts[i-c.first]
		}
		out = append(out, bar)
	}
	return out
}

// SlowestFromMs 最慢的 n 个都不短于多少毫秒（往短里取到整格，不会漏）；不到 n 个时为 0
func (c *LatencyCounts) SlowestFromMs(n uint64) float64 {
	var above uint64
	for i := len(c.counts) - 1; i >= 0; i-- {
		if above += c.counts[i]; above >= n && n > 0 {
			return max(0, c.lowerNs(c.first+i)-1) / 1e6
		}
	}
	return 0
}

// MinMs / MaxMs 最短、最长的一个
func (c *LatencyCounts) MinMs() float64 { return float64(c.min) / 1e6 }
func (c *LatencyCounts) MaxMs() float64 { return float64(c.max) / 1e6 }

// ends 有请求的第一格与最后一格
func (c *LatencyCounts) ends() (low, high int) {
	low = -1
	for i, n := range c.counts {
		if n == 0 {
			continue
		}
		if low < 0 {
			low = c.first + i
		}
		high = c.first + i
	}
	return low, high
}

// bucketAt 排在第 rank 位（从 0 数）的那一个落在第几格
func (c *LatencyCounts) bucketAt(rank float64) int {
	var before uint64
	last := 0
	for i, n := range c.counts {
		if n == 0 {
			continue
		}
		if last = c.first + i; float64(before+n) > rank {
			return last
		}
		before += n
	}
	return last
}

func ceilDiv(a, b int) int { return (a + b - 1) / b }

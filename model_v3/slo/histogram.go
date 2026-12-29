package slo

import (
	"math"
	"slices"
)

// Histogram 几份耗时分布合成一份。桶的边界一样的直接相加；不一样的（几种入口同时在用、中途换了入口、客户把桶调细了）
// 先各自攒着，取用时合到一起。零值可用
type Histogram struct {
	parts []histogramPart
}

type histogramPart struct {
	bounds []float64
	counts []uint64 // 比边界多一个：最后一个是超出最后边界的
}

// Add 加进一份；counts 是每一桶各自的次数（不是累计的）
func (h *Histogram) Add(bounds []float64, counts []uint64) {
	if len(bounds) == 0 {
		return
	}
	i := slices.IndexFunc(h.parts, func(p histogramPart) bool { return slices.Equal(p.bounds, bounds) })
	if i < 0 {
		h.parts = append(h.parts, histogramPart{bounds: slices.Clone(bounds), counts: make([]uint64, len(bounds)+1)})
		i = len(h.parts) - 1
	}
	for k, n := range counts {
		h.parts[i].counts[min(k, len(bounds))] += n
	}
}

// Append 把另一份（可能已经是几份合的）加进来
func (h *Histogram) Append(other Histogram) {
	for _, p := range other.parts {
		h.Add(p.bounds, p.counts)
	}
}

// Merged 合起来的边界与每一桶的次数。边界不一样的取它们的并集，一桶跨着几格时按宽度分给各格 —— 与 HistogramPercentile
// 在一桶里按直线估是同一个假设，所以不另外多出误差。超出一份自己最后边界的，算在紧挨着它的那一格：只知道不比它短
func (h *Histogram) Merged() (bounds []float64, counts []uint64) {
	parts := slices.DeleteFunc(slices.Clone(h.parts), func(p histogramPart) bool { return p.total() == 0 })
	switch len(parts) {
	case 0:
		if len(h.parts) == 0 {
			return nil, nil
		}
		return h.parts[0].bounds, h.parts[0].counts
	case 1:
		return parts[0].bounds, parts[0].counts
	}
	for _, p := range parts {
		bounds = append(bounds, p.bounds...)
	}
	slices.Sort(bounds)
	bounds = slices.Compact(bounds)
	shares := make([]float64, len(bounds)+1)
	for _, p := range parts {
		p.spread(bounds, shares)
	}
	return bounds, wholeCounts(shares)
}

func (p histogramPart) total() (n uint64) {
	for _, c := range p.counts {
		n += c
	}
	return n
}

// spread 把这一份分到更细的边界上
func (p histogramPart) spread(bounds []float64, shares []float64) {
	lower := 0.0
	for i, upper := range p.bounds {
		below := lower
		for k, b := range bounds {
			if b <= lower || b > upper {
				continue
			}
			shares[k] += float64(p.counts[i]) * (b - below) / (upper - lower)
			below = b
		}
		lower = upper
	}
	last, _ := slices.BinarySearch(bounds, p.bounds[len(p.bounds)-1])
	shares[last+1] += float64(p.counts[len(p.bounds)])
}

// wholeCounts 分出来的小数凑成整数，合计不变
func wholeCounts(shares []float64) []uint64 {
	out := make([]uint64, len(shares))
	sum, given := 0.0, uint64(0)
	for i, s := range shares {
		sum += s
		upTo := uint64(math.Round(sum))
		out[i] = upTo - given
		given = upTo
	}
	return out
}

// CoarseBounds 边界比这还少的算分得很粗：P95 落在一大格里，只是估的。有的入口默认只有四档（到 0.1、0.3、1.2、5 秒）
const CoarseBounds = 8

// Coarse 有请求的几份里有没有分得很粗的
func (h *Histogram) Coarse() bool {
	return slices.ContainsFunc(h.parts, func(p histogramPart) bool { return len(p.bounds) < CoarseBounds && p.total() > 0 })
}

// P95Floor 这几个入口合起来的 P95 是不是估的（有分得很粗的，见 Coarse）；是的话，它确定不低于多少毫秒 —— 按自己那几档数出来的，不靠估。
// 边界不一样的几份混在一起时说不出，为 0
func P95Floor(items []IngressSLO) (estimated bool, floorMs float64) {
	var h Histogram
	for i := range items {
		if items[i].TotalRequests > 0 {
			estimated = estimated || items[i].LatencyCoarse
			h.Add(splitBuckets(items[i].LatencyBuckets))
		}
	}
	if !estimated || len(h.parts) != 1 || len(h.parts[0].bounds) >= CoarseBounds {
		return estimated, 0
	}
	return true, PercentileFloor(h.parts[0].bounds, h.parts[0].counts, 0.95)
}

// PercentileFloor 分位数至少是多少：它落在的那一格的下边。一格里具体在哪儿是估的，这个数不是
func PercentileFloor(bounds []float64, counts []uint64, p float64) float64 {
	var total, reached uint64
	for _, c := range counts {
		total += c
	}
	for i, c := range counts {
		reached += c
		if c > 0 && float64(reached) >= float64(total)*p {
			if i == 0 {
				return 0
			}
			return bounds[min(i, len(bounds))-1]
		}
	}
	return 0
}

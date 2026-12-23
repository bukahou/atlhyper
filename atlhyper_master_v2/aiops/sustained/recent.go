package sustained

import (
	"math"
	"time"
)

// maxSums 最多用前后多少份合计（隔 5 分钟一份，55 分钟）
const maxSums = 12

// recent 最近 5 分钟的合计（value 取要合计的那一项）。
//
// 把时间从现在往回切成 5 分钟一段，每隔 5 分钟的一份「最近 15 分钟」就是相邻三段的和。段数比和数多两个，
// 差的这两个自由度取「各段之间变得最少」的那一种（相邻两段差的绝对值加起来最小，也不能是负的）：
// 一直没变、变了一次、坏了一下又好，都推得准；主控刚启动、手里只有一份时就是三分之一
func (r ring) recent(value func(reading) float64) float64 {
	if len(r) == 0 {
		return 0
	}
	last := r[len(r)-1]
	var sums [maxSums]float64
	n := 0
	for ; n < maxSums; n++ {
		v, ok := r.at(last.at.Add(-time.Duration(n)*recentSpan), value)
		if !ok {
			break
		}
		sums[n] = v
	}
	if n == 0 {
		return 0
	}
	return min(max(leastChange(sums[:n]), 0), sums[0])
}

// segment 一段的个数写成 fixed + p·older + q·oldest（最早的两段是未知数）
type segment struct{ fixed, p, q float64 }

func (s segment) minus(o segment) segment {
	return segment{s.fixed - o.fixed, s.p - o.p, s.q - o.q}
}

func (s segment) at(p, q float64) float64 { return s.fixed + s.p*p + s.q*q }

// leastChange 已知每相邻三段的和（从现在往回），给出最近一段；取各段变得最少的那一种
func leastChange(sums []float64) float64 {
	n := len(sums)
	var segments [maxSums + 2]segment
	segments[n], segments[n+1] = segment{p: 1}, segment{q: 1}
	for i := n - 1; i >= 0; i-- {
		segments[i] = segment{fixed: sums[i]}.minus(segments[i+1]).minus(segments[i+2])
	}
	all := segments[:n+2]
	var steps [maxSums + 1]segment
	for i := range n + 1 {
		steps[i] = all[i].minus(all[i+1])
	}
	cost := func(p, q float64) (total float64) {
		for i := range n + 1 {
			total += math.Abs(steps[i].at(p, q))
		}
		for _, s := range all {
			total += 10 * max(-s.at(p, q), 0)
		}
		return total
	}
	// 最小的一点上至少有两个「相邻两段相同」，或有一段正好是 0：把这样的两两交点都试一遍
	var lines [2*maxSums + 3]segment
	copy(lines[:], steps[:n+1])
	copy(lines[n+1:], all)
	bestP, bestQ := sums[n-1]/3, sums[n-1]/3
	best := cost(bestP, bestQ)
	for i := range 2*n + 3 {
		for j := range i {
			a, b := lines[i], lines[j]
			det := a.p*b.q - a.q*b.p
			if math.Abs(det) < 1e-9 {
				continue
			}
			p, q := (a.q*b.fixed-b.q*a.fixed)/det, (b.p*a.fixed-a.p*b.fixed)/det
			if c := cost(p, q); c < best-1e-9 {
				best, bestP, bestQ = c, p, q
			}
		}
	}
	return segments[0].at(bestP, bestQ)
}

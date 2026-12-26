// Package spell 从一分钟一分钟的数里看出坏着的各段：从哪一分钟坏起、哪一分钟好了、中间好没好过。
//
// 每一分钟按「坏着」与「好着」哪个更说得通给一个分（自然对数的比值，正的像坏着），再找一种分段：各段里的分加起来最高，
// 每换一次扣 switchCost。请求多的一两分钟就说得清；请求少的一分钟里没几个，分也小，自然要多看几分钟，不用另设门槛
package spell

import (
	"math"
	"time"
)

const (
	// switchCost 从好到坏、从坏到好各要这么多分才换
	switchCost = 3.5
	// mostBad、mostGood 一分钟最多算这么多分。中间孤零零好的一分钟说明不了好过，不到换两次的；坏得很明显的一分钟单独也算一段
	mostBad  = 8
	mostGood = 5
	// Sure 末尾是坏着还是好了，到这么多分（一百比一）才算肯定
	Sure = 4.6
)

// Minute 一分钟。Weight 正的像坏着、负的像好着；说不出的（没有请求）为 0，跟着前后
type Minute struct {
	From, To time.Time
	Weight   float64
}

// Span 坏着的一段
type Span struct{ From, To time.Time }

// Spells 坏着的各段
type Spells struct {
	Bad []Span
	// Going 最后一段到末尾还没完；Sure 末尾是坏着（或好了）有多肯定
	Going bool
	Sure  float64
}

// Settled 末尾已经好了，而且肯定
func (s Spells) Settled() bool { return !s.Going && s.Sure >= Sure }

// Share 一分钟里 n 个请求坏了 k 个：好着的时候坏 good 成，坏着的时候坏 bad 成（都是 0–1）
func Share(n, k, good, bad float64) float64 {
	return k*math.Log(bad/good) + (n-k)*math.Log((1-bad)/(1-good))
}

// Fewer 一分钟里来了 n 个请求，平时该来 expected 个；坏着的时候只来 left 成
func Fewer(n, expected, left float64) float64 {
	return n*math.Log(left) + expected*(1-left)
}

// More 一分钟里来了 n 条，平时该来 expected 条；坏着的时候来 times 倍
func More(n, expected, times float64) float64 {
	return n*math.Log(times) - expected*(times-1)
}

// Split 分段。minutes 从早到晚
func Split(minutes []Minute) (out Spells) {
	if len(minutes) == 0 {
		return out
	}
	type step struct{ toBad, toGood bool } // 这一分钟的坏（好）是从前一分钟的好（坏）换过来的
	steps := make([]step, len(minutes))
	good, bad := 0.0, -float64(switchCost) // 先当是好着的
	for i, m := range minutes {
		w := min(max(m.Weight, -mostGood), mostBad)
		nextGood, nextBad := good, bad
		if bad-switchCost > good {
			nextGood, steps[i].toGood = bad-switchCost, true
		}
		if good-switchCost > bad {
			nextBad, steps[i].toBad = good-switchCost, true
		}
		good, bad = nextGood, nextBad+w
	}
	out.Going = bad > good
	inBad, changed := out.Going, false
	var last *Span
	for i := len(minutes) - 1; i >= 0; i-- {
		if !changed {
			out.Sure += math.Abs(min(max(minutes[i].Weight, -mostGood), mostBad))
		}
		if inBad {
			if last == nil {
				out.Bad = append(out.Bad, Span{To: minutes[i].To})
				last = &out.Bad[len(out.Bad)-1]
			}
			last.From = minutes[i].From
		}
		if inBad && steps[i].toBad || !inBad && steps[i].toGood {
			inBad, last, changed = !inBad, nil, true
		}
	}
	for i, j := 0, len(out.Bad)-1; i < j; i, j = i+1, j-1 {
		out.Bad[i], out.Bad[j] = out.Bad[j], out.Bad[i]
	}
	return out
}

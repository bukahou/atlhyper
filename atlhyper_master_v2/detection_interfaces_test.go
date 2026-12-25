package atlhyper_master_v2

import (
	"math/rand/v2"
	"time"
)

// sceneOp 服务的一个接口：各有各的份量、快慢、失败率。平时各接口的份量加起来是 1
type sceneOp struct {
	name                             string
	share, medianMs, spread, failing float64
	// more 它的请求是平时的几倍；slower、fails 它自己变慢、失败
	more, slower, fails change
}

// slotOf 一个服务这一格里的请求；分接口的一个个接口生成，再合起来（Agent 报的是整个服务一行）
func (w *sceneWorld) slotOf(rng *rand.Rand, a *sceneApp, at time.Time, rate, failing, slower float64, each func() (times, plus float64)) trafficSlot {
	if len(a.ops) == 0 {
		return a.slot(rng, at, rate, failing, slower, each)
	}
	sum, extra := trafficSlot{latency: make([]float32, latencyBins)}, max(failing-a.failing, 0)
	for _, op := range a.ops {
		one := sceneApp{medianMs: op.medianMs, spread: op.spread}
		s := one.slot(rng, at, rate*op.share*op.more.at(at, 1), min(op.fails.at(at, op.failing)+extra, 1), slower*op.slower.at(at, 1), each)
		sum.calls, sum.errors, sum.sumMs = sum.calls+s.calls, sum.errors+s.errors, sum.sumMs+s.sumMs
		sum.last, sum.slow = max(sum.last, s.last), max(sum.slow, s.slow)
		for i, n := range s.latency {
			sum.latency[i] += n
		}
	}
	return sum
}

// mixAt 分接口的服务此刻真的怎么样：请求一共是平时的几倍；自己变慢的那个接口慢几倍（份量够大的才算）；
// 因为接口自己变坏而多出来的失败。份量变了、各接口照旧的，后两样都不变
func (a *sceneApp) mixAt(at time.Time) (total, slower, failing float64) {
	if len(a.ops) == 0 {
		return 1, 1, 0
	}
	for _, op := range a.ops {
		total += op.share * op.more.at(at, 1)
	}
	slower = 1
	for _, op := range a.ops {
		share := op.share * op.more.at(at, 1) / max(total, 1e-9)
		if share >= opMatters {
			slower = max(slower, op.slower.at(at, 1))
		}
		failing += share * max(op.fails.at(at, op.failing)-op.failing, 0)
	}
	return total, slower, failing
}

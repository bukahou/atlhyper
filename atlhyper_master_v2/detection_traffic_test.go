package atlhyper_master_v2

import (
	"math"
	"math/rand/v2"
	"time"

	"AtlHyper/model_v3/apm"
)

// 检测情形里的请求与错误日志：按 30 秒一格随机生成，再照 Agent 的查询口径滚动汇总
// （服务统计看最近 15 分钟，入口与错误日志看最近 5 分钟）。一处突然变坏时，汇总出来的读数是一段斜坡，与真的一样

const (
	sceneSlot       = 30 * time.Second                    // Agent 的遥测查询 30 秒刷新一次
	serviceSlots    = int(apm.SnapshotWindow / sceneSlot) // 服务统计的窗口
	recentSlots     = int(5 * time.Minute / sceneSlot)    // 入口、错误日志的窗口
	latencyBins     = 400
	latencyBinStep  = 0.03 // 相邻两格差 3%
	maxSampledCalls = 150  // 一格里最多逐个抽这么多个请求的耗时，再多的按比例放大
)

// latencyBin 耗时落在第几格（对数刻度，从 0.5 毫秒起）
func latencyBin(ms float64) int {
	return min(max(int(math.Log(ms/0.5)/latencyBinStep), 0), latencyBins-1)
}

func binLatency(i int) float64 { return 0.5 * math.Exp((float64(i)+0.5)*latencyBinStep) }

// trafficSlot 一个服务一格（30 秒）里的请求
type trafficSlot struct {
	calls, errors int64
	sumMs         float64
	latency       []float32 // 各耗时格里的请求数
	last, slow    int64     // 最新一个请求、最近一个慢请求的时刻（Unix 纳秒）
	logErrors     int64
}

// trafficWindow 一个服务最近 15 分钟的请求，逐格滚动
type trafficWindow struct {
	slots   [serviceSlots]trafficSlot
	next    int
	latency [latencyBins]float32
	// calls / errors 15 分钟里的合计
	calls, errors int64
	sumMs         float64
	// future 时刻在将来的几格（那台节点的钟快了）
	future []trafficSlot
}

// push 新的一格进来，最早的一格移出
func (w *trafficWindow) push(s trafficSlot) {
	old := &w.slots[w.next]
	w.calls, w.errors, w.sumMs = w.calls-old.calls+s.calls, w.errors-old.errors+s.errors, w.sumMs-old.sumMs+s.sumMs
	for i, n := range old.latency {
		w.latency[i] -= n
	}
	for i, n := range s.latency {
		w.latency[i] += n
	}
	w.slots[w.next] = s
	w.next = (w.next + 1) % serviceSlots
}

// recent 最近 n 格的合计
func (w *trafficWindow) recent(n int) (sum trafficSlot) {
	for i := range n {
		s := &w.slots[(w.next-1-i+2*serviceSlots)%serviceSlots]
		sum.calls, sum.errors, sum.sumMs, sum.logErrors = sum.calls+s.calls, sum.errors+s.errors, sum.sumMs+s.sumMs, sum.logErrors+s.logErrors
	}
	return sum
}

func (w *trafficWindow) quantile(q float64) float64 {
	total := float32(0)
	for _, n := range w.latency {
		total += max(n, 0)
	}
	seen, want := float32(0), float32(q)*total
	for i, n := range w.latency {
		if seen += max(n, 0); n > 0.001 && seen >= want {
			return binLatency(i)
		}
	}
	return 0
}

// row Agent 报的这个服务的一行；窗口里没有请求时没有这一行
func (w *trafficWindow) row(a *sceneApp) (apm.APMService, bool) {
	if w = w.withFuture(); w.calls == 0 {
		return apm.APMService{}, false
	}
	calls := float64(w.calls)
	row := apm.APMService{Namespace: a.ns, Name: a.name, Environment: "prod", K8sNamespace: a.ns, WorkloadKind: a.kind(), WorkloadName: a.name,
		SpanCount: w.calls, ErrorCount: w.errors, SuccessRate: math.Round((1-float64(w.errors)/calls)*10000) / 10000, RPS: calls / apm.SnapshotWindow.Seconds(),
		AvgDurationMs: w.sumMs / calls, P50Ms: w.quantile(0.5), P95Ms: w.quantile(0.95), P99Ms: w.quantile(0.99)}
	for i := range w.slots {
		row.LatestSpanUnixNano = max(row.LatestSpanUnixNano, w.slots[i].last)
		row.LatestSlowUnixNano = max(row.LatestSlowUnixNano, w.slots[i].slow)
	}
	return row, true
}

// sampled 只采到 kept 这么多时统计里剩下的：请求、失败、耗时分布按比例少，错误日志不变
func (s trafficSlot) sampled(rng *rand.Rand, kept float64) trafficSlot {
	out := trafficSlot{calls: min(poisson(rng, float64(s.calls)*kept), s.calls), logErrors: s.logErrors}
	if out.calls == 0 {
		return out
	}
	share := float64(out.calls) / float64(s.calls)
	out.errors, out.sumMs, out.last, out.slow = min(poisson(rng, float64(s.errors)*share), out.calls), s.sumMs*share, s.last, s.slow
	out.latency = make([]float32, len(s.latency))
	for i, n := range s.latency {
		out.latency[i] = n * float32(share)
	}
	return out
}

// poisson 平均 mean 次的随机次数
func poisson(rng *rand.Rand, mean float64) int64 {
	if mean <= 0 {
		return 0
	}
	if mean > 60 {
		return max(int64(math.Round(mean+math.Sqrt(mean)*rng.NormFloat64())), 0)
	}
	limit, product, n := math.Exp(-mean), rng.Float64(), int64(0)
	for product > limit {
		product *= rng.Float64()
		n++
	}
	return n
}

// daily 一天里的起伏：下午两点最高、凌晨两点最低，周末少三成；1 是全天的平均
func daily(now time.Time, swing float64) float64 {
	hour := float64(now.Hour()) + float64(now.Minute())/60
	level := 1 + swing*math.Cos((hour-14)/24*2*math.Pi)
	if d := now.Weekday(); d == time.Saturday || d == time.Sunday {
		level *= 0.7
	}
	return level
}

// drift 慢慢漂的随机起伏（前后几格相关，不是每格独立的白噪声）
type drift struct{ value float64 }

func (d *drift) step(rng *rand.Rand, spread float64) float64 {
	const keep = 0.9
	d.value = keep*d.value + math.Sqrt(1-keep*keep)*spread*rng.NormFloat64()
	return math.Exp(d.value)
}

// slot 一个服务这一格里的请求：rate 每秒几个，failing 失败的比例，slower 比平时慢几倍；
// each 各个请求另外慢几倍、多等几毫秒（nil = 都一样）
func (a *sceneApp) slot(rng *rand.Rand, now time.Time, rate, failing, slower float64, each func() (times, plus float64)) trafficSlot {
	s := trafficSlot{calls: poisson(rng, rate*sceneSlot.Seconds())}
	if s.calls == 0 {
		return s
	}
	s.errors = min(poisson(rng, float64(s.calls)*failing), s.calls)
	if s.calls < 20 { // 请求少时逐个掷，不按平均数放
		s.errors = 0
		for range s.calls {
			if rng.Float64() < failing {
				s.errors++
			}
		}
	}
	sampled := min(s.calls, maxSampledCalls)
	weight := float64(s.calls) / float64(sampled)
	s.latency = make([]float32, latencyBins)
	at := now.Add(-time.Duration(rng.Int64N(int64(sceneSlot) / max(s.calls, 1)))).UnixNano()
	s.last = at
	for range sampled {
		ms := a.medianMs * slower * math.Exp(a.spread*rng.NormFloat64())
		if each != nil {
			times, plus := each()
			ms = ms*times + plus
		}
		s.sumMs += ms * weight
		s.latency[latencyBin(ms)] += float32(weight)
		if ms > apm.HighP99LatencyMs {
			s.slow = at
		}
	}
	return s
}

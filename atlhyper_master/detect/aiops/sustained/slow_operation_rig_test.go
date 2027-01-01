package sustained

import (
	"context"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
)

// simOperation 一个接口：平时每秒几个、中位数多少毫秒、离散程度；more、slower 是那一刻变成几倍（nil = 照平时）
type simOperation struct {
	name                string
	rate, median, sigma float64
	more, slower        func(at time.Time) float64
	born                time.Time // 这之前没有这个接口；零 = 一直有
	// rare 有几成请求要多花十几倍（没命中缓存之类）；nil = 没有
	rare func(at time.Time) float64
}

// rareTimes 没命中缓存的慢多少倍
const rareTimes = 12

func (o *simOperation) rareAt(at time.Time) float64 {
	if o.rare == nil {
		return 0
	}
	return o.rare(at)
}

func timesAt(f func(time.Time) float64, at time.Time) float64 {
	if f == nil {
		return 1
	}
	return f(at)
}

// from at 起变成 times 倍；until 之后回到原样（零 = 不回）
func from(at time.Time, times float64, until time.Time) func(time.Time) float64 {
	return func(now time.Time) float64 {
		if now.Before(at) || !until.IsZero() && !now.Before(until) {
			return 1
		}
		return times
	}
}

// simShop 一个服务分成几个接口：每 30 秒一格，滚成「最近 15 分钟」；按小时的统计照同一套样子现造
type simShop struct {
	key     string
	ops     []*simOperation
	since   time.Time // 从什么时候起有按小时的统计；零 = 一直有
	rng     *rand.Rand
	slots   map[string][]simSlotData
	stored  map[int64]map[string]apm.RequestStats
	hourAsk int // 各接口的小时统计读过几次
}

func newShop(name string, seed uint64, ops ...*simOperation) *simShop {
	return &simShop{key: keyOf(name), ops: ops, rng: rand.New(rand.NewPCG(seed, 5)), slots: map[string][]simSlotData{}, stored: map[int64]map[string]apm.RequestStats{}}
}

// lognormalCounts n 个请求按对数正态落进各格：位置取分位数，不抽
func addLognormal(bins *[simBins]float64, n, median, sigma float64) (sumMs float64) {
	const parts = 200
	for i := range parts {
		ms := median * math.Exp(sigma*math.Sqrt2*math.Erfinv(2*(float64(i)+0.5)/parts-1))
		bins[min(max(int(math.Log(ms/0.1)/binStep), 0), simBins-1)] += n / parts
		sumMs += ms * n / parts
	}
	return sumMs
}

func statsOf(bins *[simBins]float64, sumMs float64) apm.RequestStats {
	counts, total := map[uint16]uint64{}, uint64(0)
	for i, n := range bins {
		if k := uint64(math.Round(n)); k > 0 {
			counts[apm.LatencyBucketOf(uint64(binMs(i)*1e6))] += k
			total += k
		}
	}
	var buckets []uint16
	for b := range counts {
		buckets = append(buckets, b)
	}
	slices.Sort(buckets)
	each := make([]uint64, len(buckets))
	for i, b := range buckets {
		each[i] = counts[b]
	}
	encoded, _ := apm.EncodeLatencyCounts(buckets, each)
	return apm.RequestStats{Count: int64(total), SumNs: uint64(sumMs * 1e6), MinNs: 1, MaxNs: 1e14, Latency: encoded}
}

// hour 一个整点小时里各接口的合计；空名字是整个服务
func (s *simShop) hour(hour time.Time) map[string]apm.RequestStats {
	if out := s.stored[hour.Unix()]; out != nil {
		return out
	}
	out, all, allMs := map[string]apm.RequestStats{}, [simBins]float64{}, 0.0
	for _, op := range s.ops {
		bins, sum := [simBins]float64{}, 0.0
		for at := hour; at.Before(hour.Add(time.Hour)); at = at.Add(5 * time.Minute) {
			if at.Before(op.born) || at.Before(s.since) {
				continue
			}
			n := op.rate * 300 * timesAt(op.more, at)
			ms, rare := op.median*timesAt(op.slower, at), op.rareAt(at)
			sum += addLognormal(&bins, n*(1-rare), ms, op.sigma) + addLognormal(&bins, n*rare, rareTimes*ms, op.sigma)
		}
		if sum > 0 {
			out[op.name] = statsOf(&bins, sum)
		}
		for i, n := range bins {
			all[i] += n
		}
		allMs += sum
	}
	if allMs > 0 {
		out[""] = statsOf(&all, allMs)
	}
	s.stored[hour.Unix()] = out
	return out
}

// simCluster 几个服务一起放
type simCluster struct {
	t       *testing.T
	shops   []*simShop
	now     time.Time
	tracker *Tracker
	around  Around
	stale   bool // 这一路查不了
	frozen  bool // 只有各接口的那一路查不了：Agent 沿用上一份
	last    []apm.OperationStats
	kept    time.Time // 从什么时候起存着按小时的统计：更早的没有；零 = 一直有
}

func newSimCluster(t *testing.T, shops ...*simShop) *simCluster {
	c := &simCluster{t: t, shops: shops, now: simEpoch.Add(simStart + 10*time.Hour), around: quietAround()}
	c.tracker = NewTracker(c)
	return c
}

func (c *simCluster) ServicesHour(_ context.Context, _ string, hour time.Time) (*cluster.ServicesHour, error) {
	if hour.Add(time.Hour+10*time.Minute).After(c.now) || hour.Before(c.kept) {
		return nil, nil
	}
	out := &cluster.ServicesHour{LogsStored: true}
	for _, s := range c.shops {
		if all, ok := s.hour(hour)[""]; ok {
			id, _ := aiops.ParseServiceKey(s.key)
			out.Services = append(out.Services, apm.HourService{Hour: hour.Unix(), Name: id.Name, Namespace: id.Namespace, Environment: id.Env, RequestStats: all})
		}
	}
	return out, nil
}

func (c *simCluster) OperationsHour(_ context.Context, _ string, hour time.Time) (rows []apm.HourOperation, ok bool, err error) {
	if hour.Add(time.Hour+10*time.Minute).After(c.now) || hour.Before(c.kept) {
		return nil, false, nil
	}
	for _, s := range c.shops {
		s.hourAsk++
		id, _ := aiops.ParseServiceKey(s.key)
		for name, stats := range s.hour(hour) {
			if name != "" {
				rows = append(rows, apm.HourOperation{Hour: hour.Unix(), Service: id.Name, Namespace: id.Namespace, Environment: id.Env, Operation: name, RequestStats: stats})
			}
		}
	}
	return rows, true, nil
}

// step 过 30 秒，给出这一份快照之后在报的
func (c *simCluster) step() []Finding {
	c.now = c.now.Add(simSlot)
	otel := &cluster.OTelSnapshot{Freshness: &cluster.SignalFreshness{MetricsAt: c.now}}
	for _, s := range c.shops {
		id, _ := aiops.ParseServiceKey(s.key)
		all, sum := [simBins]float64{}, simSlotData{}
		for _, op := range s.ops {
			one := simSlotData{}
			if !c.now.Before(op.born) {
				rate, ms := op.rate*timesAt(op.more, c.now), op.median*timesAt(op.slower, c.now)
				one = shape{rate: func(time.Time) float64 { return rate }, ms: func(at time.Time, rng *rand.Rand) float64 {
					if rng.Float64() < op.rareAt(at) {
						return rareTimes * lognormal(ms, op.sigma)(at, rng)
					}
					return lognormal(ms, op.sigma)(at, rng)
				}}.slot(s.rng, c.now.Add(-simSlot), simSlot)
			}
			s.slots[op.name] = append(s.slots[op.name], one)
			s.slots[op.name] = s.slots[op.name][max(len(s.slots[op.name])-30, 0):]
			bins, own := [simBins]float64{}, simSlotData{}
			for _, slot := range s.slots[op.name] {
				own.n, own.sum, own.latest = own.n+slot.n, own.sum+slot.sum, max(own.latest, slot.latest)
				for i, n := range slot.bins {
					bins[i] += n
				}
			}
			if own.n == 0 {
				continue
			}
			for i, n := range bins {
				all[i] += n
			}
			sum.n, sum.sum, sum.latest = sum.n+own.n, sum.sum+own.sum, max(sum.latest, own.latest)
			otel.APMOperations = append(otel.APMOperations, apm.OperationStats{ServiceName: id.Name, Namespace: id.Namespace, Environment: id.Env, OperationName: op.name, SpanCount: int64(own.n),
				AvgDurationMs: own.sum / own.n, P50Ms: quantileOf(&bins, own.n, 0.5), P95Ms: quantileOf(&bins, own.n, 0.95), P99Ms: quantileOf(&bins, own.n, 0.99)})
		}
		if sum.n > 0 {
			otel.APMServices = append(otel.APMServices, apm.APMService{Name: id.Name, Namespace: id.Namespace, Environment: id.Env, SpanCount: int64(sum.n), AvgDurationMs: sum.sum / sum.n,
				P50Ms: quantileOf(&all, sum.n, 0.5), P95Ms: quantileOf(&all, sum.n, 0.95), P99Ms: quantileOf(&all, sum.n, 0.99), LatestSpanUnixNano: sum.latest})
		}
	}
	if c.frozen {
		otel.APMOperations = c.last
	}
	c.last = otel.APMOperations
	return c.tracker.Observe(Round{ClusterID: "east", At: c.now, OTel: otel, ServicesStale: c.stale, Around: c.around})
}

// toldSpan 在报的一段：说的是哪个服务、哪个接口（空 = 整个服务）
type toldSpan struct {
	service, operation string
	from, to           time.Duration // 从 play 开始算
	first, last        Finding
}

// play 放这么久，给出报过的每一段；说的换了一样就是新的一段
func (c *simCluster) play(lasts time.Duration) (out []toldSpan) {
	began := c.now
	for c.now.Sub(began) < lasts {
		found := c.step()
		at := c.now.Sub(began)
		for _, f := range found {
			operation := ""
			if f.Usual.OnlyOperation {
				operation = f.Usual.Operation.Name
			}
			i := slices.IndexFunc(out, func(s toldSpan) bool {
				return s.service == f.Service && s.operation == operation && at-s.to <= simSlot
			})
			if i < 0 {
				out, i = append(out, toldSpan{service: f.Service, operation: operation, from: at, first: f}), len(out)
			}
			out[i].to, out[i].last = at, f
		}
	}
	return out
}

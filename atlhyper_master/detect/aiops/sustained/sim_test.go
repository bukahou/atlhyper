package sustained

import (
	"context"
	"math"
	"math/rand/v2"
	"slices"
	"testing"
	"time"

	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	logmodel "AtlHyper/model_v3/log"
)

// 造一个服务的请求：每 30 秒一格，照 Agent 的口径滚成「最近 15 分钟」；按小时的统计从同一份流量里加

const (
	simSlot  = 30 * time.Second
	simBins  = 420
	binStep  = 0.03
	simStart = 7 * 24 * time.Hour // 先有七天历史
)

var simEpoch = time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC) // 周一

type shape struct {
	name string
	// rate 每秒几个；ms 一个请求多少毫秒；fails 失败的比例；logs 除了失败的那些，每秒另外几条错误日志
	rate  func(t time.Time) float64
	ms    func(t time.Time, rng *rand.Rand) float64
	fails func(t time.Time) float64
	logs  func(t time.Time) float64
	// kept 送来几成链路（nil = 全送）；mute 送来的没写比例
	kept func(t time.Time) float64
	mute bool
}

type simSlotData struct {
	n, errs, logs, sum float64
	total              float64 // 按写着的比例，一共几个
	latest             int64
	bins               map[int]float64
}

type simHours map[int64]*cluster.ServicesHour

func (h simHours) ServicesHour(_ context.Context, _ string, hour time.Time) (*cluster.ServicesHour, error) {
	return h[hour.Unix()], nil
}

func poissonOf(rng *rand.Rand, mean float64) float64 {
	if mean > 50 {
		return max(math.Round(mean+math.Sqrt(mean)*rng.NormFloat64()), 0)
	}
	n, p, limit := 0.0, rng.Float64(), math.Exp(-mean)
	for p > limit {
		p *= rng.Float64()
		n++
	}
	return n
}

func (s shape) slot(rng *rand.Rand, t time.Time, d time.Duration) simSlotData {
	kept := 1.0
	if s.kept != nil {
		kept = s.kept(t)
	}
	out := simSlotData{n: poissonOf(rng, s.rate(t)*kept*d.Seconds()), bins: map[int]float64{}}
	if out.total = out.n; !s.mute {
		out.total /= kept
	}
	if s.logs != nil {
		out.logs = poissonOf(rng, s.logs(t)*d.Seconds())
	}
	if out.n == 0 {
		return out
	}
	fails := 0.001
	if s.fails != nil {
		fails = s.fails(t)
	}
	out.errs = min(poissonOf(rng, out.n*fails), out.n)
	out.logs += out.errs
	sampled := min(out.n, 80)
	for range int(sampled) {
		ms := s.ms(t, rng)
		out.sum += ms * out.n / sampled
		out.bins[min(max(int(math.Log(ms/0.1)/binStep), 0), simBins-1)] += out.n / sampled
	}
	out.latest = t.Add(d - time.Duration(rng.Float64()*float64(d)/out.n)).UnixNano()
	return out
}

func binMs(i int) float64 { return 0.1 * math.Exp((float64(i)+0.5)*binStep) }

func quantileOf(bins *[simBins]float64, total, q float64) float64 {
	seen := 0.0
	for i, n := range bins {
		if seen += n; n > 0 && seen >= q*total {
			return binMs(i)
		}
	}
	return 0
}

func hourRow(slots []simSlotData, hour time.Time) *cluster.ServicesHour {
	bins, sum := [simBins]float64{}, simSlotData{}
	for _, s := range slots {
		sum.n, sum.total, sum.errs, sum.logs, sum.sum = sum.n+s.n, sum.total+s.total, sum.errs+s.errs, sum.logs+s.logs, sum.sum+s.sum
		for i, n := range s.bins {
			bins[i] += n
		}
	}
	counts := map[uint16]uint64{}
	for i, n := range bins {
		if n >= 0.5 {
			counts[apm.LatencyBucketOf(uint64(binMs(i)*1e6))] += uint64(math.Round(n))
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
	out := &cluster.ServicesHour{LogsStored: true, Logs: []logmodel.HourLogs{{Service: "app", Namespace: "shop", Environment: "prod", Severity: "ERROR", Count: int64(sum.logs)}}}
	if sum.n > 0 {
		out.Services = []apm.HourService{{Hour: hour.Unix(), Name: "app", Namespace: "shop", Environment: "prod", RequestStats: apm.RequestStats{
			Count: int64(sum.n), Errors: int64(sum.errs), SumNs: uint64(sum.sum * 1e6), MinNs: 1, MaxNs: 1e14, Latency: encoded, Estimated: sum.total}}}
	}
	return out
}

type simFinding struct {
	Finding
	at time.Time // 第一次报出来
	// until 最后一次报；fresh 最后一次有新证据的；escalates 报了满 5 分钟之后第一次有新证据的（状态机这时才升级、告诉人）
	until, fresh, escalates time.Time
}

// play 先造七天历史，再放 lasts 这么久，给出报过的（同一种、同一个起点算一次）
func play(t *testing.T, s shape, seed uint64, lasts time.Duration) []simFinding {
	t.Helper()
	rng, hours := rand.New(rand.NewPCG(seed, 11)), simHours{}
	begin := simEpoch.Add(simStart)
	for h := simEpoch; h.Before(begin); h = h.Add(time.Hour) {
		var slots []simSlotData
		for at := h; at.Before(h.Add(time.Hour)); at = at.Add(3 * time.Minute) {
			slots = append(slots, s.slot(rng, at, 3*time.Minute))
		}
		hours[h.Unix()] = hourRow(slots, h)
	}
	tracker, window, bins := NewTracker(hours), []simSlotData{}, [simBins]float64{}
	var out []simFinding
	var hour []simSlotData
	for at := begin; at.Before(begin.Add(lasts)); at = at.Add(simSlot) {
		one := s.slot(rng, at, simSlot)
		window, hour = append(window, one), append(hour, one)
		for i, n := range one.bins {
			bins[i] += n
		}
		if len(window) > 30 {
			for i, n := range window[0].bins {
				bins[i] = max(bins[i]-n, 0)
			}
			window = window[1:]
		}
		now := at.Add(simSlot)
		if now.Truncate(time.Hour).Equal(now) {
			hours[now.Add(-time.Hour).Unix()], hour = hourRow(hour, now.Add(-time.Hour)), nil
		}
		sum := simSlotData{}
		for _, w := range window {
			sum.n, sum.total, sum.errs, sum.sum, sum.latest = sum.n+w.n, sum.total+w.total, sum.errs+w.errs, sum.sum+w.sum, max(sum.latest, w.latest)
		}
		logs := 0.0
		for _, w := range window[max(len(window)-10, 0):] {
			logs += w.logs
		}
		otel := &cluster.OTelSnapshot{Freshness: &cluster.SignalFreshness{MetricsAt: now}, LogsSummary: &logmodel.Summary{ServiceErrors: []logmodel.ServiceErrorCount{}}}
		if logs > 0 {
			otel.LogsSummary.ServiceErrors = append(otel.LogsSummary.ServiceErrors, logmodel.ServiceErrorCount{Namespace: "shop", Service: "app", Environment: "prod", Count: int64(logs)})
		}
		if sum.n > 0 {
			otel.APMServices = []apm.APMService{{Namespace: "shop", Name: "app", Environment: "prod", SpanCount: int64(sum.n), ErrorCount: int64(sum.errs), Weight: apm.WeightOf(int64(sum.n), sum.total), AvgDurationMs: sum.sum / sum.n,
				P50Ms: quantileOf(&bins, sum.n, 0.5), P95Ms: quantileOf(&bins, sum.n, 0.95), P99Ms: quantileOf(&bins, sum.n, 0.99), LatestSpanUnixNano: sum.latest}}
		}
		for _, f := range tracker.Observe(Round{ClusterID: "east", At: now, OTel: otel, Around: quietAround()}) {
			i := slices.IndexFunc(out, func(o simFinding) bool { return o.Kind == f.Kind && o.Since.Equal(f.Since) })
			if i < 0 {
				out = append(out, simFinding{Finding: f, at: now})
				i = len(out) - 1
			}
			out[i].until = now
			if !f.Held {
				out[i].fresh = now
				if out[i].escalates.IsZero() && now.Sub(out[i].at) >= 5*time.Minute {
					out[i].escalates = now
				}
			}
		}
	}
	return out
}

func quietAround() Around {
	no := func(string) bool { return false }
	return Around{EntityOf: func(key string) string { return key }, NoneReady: no, Stopped: no, Troubled: no, NewPods: func(string, time.Time, time.Time) bool { return false }}
}

func lognormal(median, sigma float64) func(time.Time, *rand.Rand) float64 {
	return func(_ time.Time, rng *rand.Rand) float64 { return median * math.Exp(sigma*rng.NormFloat64()) }
}

// hourOfDay 几点（小数）
func hourOfDay(t time.Time) float64 {
	return float64(t.Hour()) + float64(t.Minute())/60 + float64(t.Second())/3600
}

// day 白天忙晚上闲，平均 mean
func day(mean, swing float64) func(time.Time) float64 {
	return func(t time.Time) float64 { return mean * (1 + swing*math.Cos((hourOfDay(t)-14)/12*math.Pi)) }
}

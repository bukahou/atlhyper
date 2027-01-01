package sustained

import (
	"context"
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model_v3/apm"
	"AtlHyper/model_v3/cluster"
	logmodel "AtlHyper/model_v3/log"
)

// steadyWorld 几个服务，每分钟请求一样多、耗时一样；改 rate / ms / fails 就是出事。历史由同样的数造，七天都一样
type steadyWorld struct {
	names     []string
	usualRate float64 // 每秒
	usualMs   float64
	hour      *cluster.ServicesHour
	rate, ms  map[string]float64
	fails     map[string]float64
	windows   map[string][]simSlotData
	tracker   *Tracker
	at        time.Time
	around    Around
	also      func(otel *cluster.OTelSnapshot) // 每份快照另外带上的
	last      *cluster.OTelSnapshot
	gone      bool      // 采集器停着：没有新数据，时刻也不往前
	found     []Finding // 最后一轮报的
}

func newSteadyWorld(names ...string) *steadyWorld {
	w := &steadyWorld{names: names, usualRate: 3, usualMs: 100, rate: map[string]float64{}, ms: map[string]float64{}, fails: map[string]float64{}, windows: map[string][]simSlotData{},
		at: simEpoch.Add(simStart + 10*time.Hour), around: quietAround(), hour: &cluster.ServicesHour{LogsStored: true}}
	encoded, _ := apm.EncodeLatencyCounts([]uint16{apm.LatencyBucketOf(100e6), apm.LatencyBucketOf(200e6)}, []uint64{10000, 800})
	for _, n := range names {
		w.rate[n], w.ms[n], w.fails[n] = w.usualRate, w.usualMs, 0.001
		w.hour.Services = append(w.hour.Services, apm.HourService{Name: n, Namespace: "shop", Environment: "prod", RequestStats: apm.RequestStats{
			Count: 10800, Errors: 11, SumNs: 10800 * 107e6, MinNs: 90e6, MaxNs: 210e6, Latency: encoded}})
	}
	w.tracker = NewTracker(simHoursAlways{w})
	return w
}

// simHoursAlways 过去的每个小时都一样
type simHoursAlways struct{ w *steadyWorld }

func (h simHoursAlways) ServicesHour(_ context.Context, _ string, hour time.Time) (*cluster.ServicesHour, error) {
	if hour.Add(70 * time.Minute).After(h.w.at) {
		return nil, nil
	}
	return h.w.hour, nil
}

func keyOf(name string) string { return aiops.ServiceKey("shop", name, "prod") }

// pass 过这么久，返回最后一轮报的（服务名 → 哪几种）
func (w *steadyWorld) pass(d time.Duration) map[string][]Kind {
	var found []Finding
	for end := w.at.Add(d); w.at.Before(end); {
		w.at = w.at.Add(simSlot)
		if w.gone {
			found = w.tracker.Observe(Round{ClusterID: "east", At: w.at, OTel: w.last, Around: w.around})
			continue
		}
		otel := &cluster.OTelSnapshot{Freshness: &cluster.SignalFreshness{MetricsAt: w.at}, LogsSummary: &logmodel.Summary{ServiceErrors: []logmodel.ServiceErrorCount{}}}
		for _, n := range w.names {
			one := simSlotData{n: w.rate[n] * simSlot.Seconds()}
			if one.n > 0 {
				one.errs, one.sum, one.latest = one.n*w.fails[n], one.n*w.ms[n], w.at.Add(-time.Second).UnixNano()
			}
			w.windows[n] = append(w.windows[n], one)
			w.windows[n] = w.windows[n][max(len(w.windows[n])-30, 0):]
			sum := simSlotData{}
			for _, s := range w.windows[n] {
				sum.n, sum.errs, sum.sum, sum.latest = sum.n+s.n, sum.errs+s.errs, sum.sum+s.sum, max(sum.latest, s.latest)
			}
			if sum.n == 0 {
				continue
			}
			mean := sum.sum / sum.n
			otel.APMServices = append(otel.APMServices, apm.APMService{Namespace: "shop", Name: n, Environment: "prod", SpanCount: int64(sum.n), ErrorCount: int64(sum.errs), AvgDurationMs: mean,
				P50Ms: mean, P95Ms: 2 * mean, P99Ms: 2.4 * mean, LatestSpanUnixNano: sum.latest})
		}
		if w.also != nil {
			w.also(otel)
		}
		w.last = otel
		found = w.tracker.Observe(Round{ClusterID: "east", At: w.at, OTel: otel, Around: w.around})
	}
	w.found = found
	out := map[string][]Kind{}
	for _, f := range found {
		id, _ := aiops.ParseServiceKey(f.Entity)
		out[id.Name] = append(out[id.Name], f.Kind)
	}
	return out
}

func want(t *testing.T, what string, got map[string][]Kind, expected string) {
	t.Helper()
	if s := fmt.Sprint(got); s != expected {
		t.Errorf("%s：报了 %s，应是 %s", what, s, expected)
	}
}

// 被调用的服务变慢、失败，带上调用它的：只报最底下那个；调用方自己多慢出来的，照报
func TestAround_OnlyTheCalleeIsReported(t *testing.T) {
	w := newSteadyWorld("front", "checkout", "orders")
	w.around.Calls = []Call{{From: keyOf("front"), To: keyOf("checkout"), PerRequest: 0.5}, {From: keyOf("checkout"), To: keyOf("orders"), PerRequest: 1}}
	w.pass(70 * time.Minute)
	w.ms["orders"], w.ms["checkout"], w.ms["front"] = 500, 500, 300 // 慢 400、400、200 毫秒
	want(t, "一路带慢", w.pass(20*time.Minute), "map[orders:[1]]")
	w.ms["front"] = 900 // 其中只有 200 是下面带的
	want(t, "最上面自己也慢了", w.pass(20*time.Minute), "map[front:[1] orders:[1]]")
	w.ms["orders"], w.ms["checkout"], w.ms["front"] = 100, 100, 100
	want(t, "都好了", w.pass(20*time.Minute), "map[]")

	w = newSteadyWorld("front", "orders")
	w.around.Calls = []Call{{From: keyOf("front"), To: keyOf("orders"), PerRequest: 1}}
	w.pass(70 * time.Minute)
	w.fails["orders"], w.fails["front"] = 0.05, 0.05
	want(t, "失败也一样", w.pass(20*time.Minute), "map[orders:[0]]")
	down := true
	w.around.NoneReady = func(entity string) bool { return down && entity == keyOf("orders") }
	w.fails["orders"], w.fails["front"] = 0.001, 0.4
	want(t, "被调用的一个就绪的都没有：另有事件", w.pass(30*time.Minute), "map[]")
}

// 请求没了：平时有人来、Pod 都好着才报；上游也没了、上游有别的事件、挪到了别的服务、自己的 Pod 都没就绪的不报
func TestAround_RequestsGone(t *testing.T) {
	gone := func(prepare func(w *steadyWorld)) map[string][]Kind {
		w := newSteadyWorld("front", "orders", "orders-next", "other")
		w.around.Calls = []Call{{From: keyOf("front"), To: keyOf("orders"), PerRequest: 1}}
		w.pass(70 * time.Minute)
		w.rate["orders"] = 0
		prepare(w)
		return w.pass(20 * time.Minute)
	}
	want(t, "归零", gone(func(*steadyWorld) {}), "map[orders:[2]]")
	want(t, "上游也没了：只报上游", gone(func(w *steadyWorld) { w.rate["front"] = 0 }), "map[front:[2]]")
	want(t, "上游有别的事件", gone(func(w *steadyWorld) { w.around.Troubled = func(e string) bool { return e == keyOf("front") } }), "map[]")
	want(t, "挪到了新版本的服务", gone(func(w *steadyWorld) { w.rate["orders-next"] = 6 }), "map[]")
	want(t, "自己的 Pod 都没就绪", gone(func(w *steadyWorld) { w.around.NoneReady = func(e string) bool { return e == keyOf("orders") } }), "map[]")
	want(t, "全都没了：分不清是采集断了", gone(func(w *steadyWorld) {
		for _, n := range w.names {
			w.rate[n] = 0
		}
	}), "map[]")
	want(t, "集群里的全都没了，外面的机器上的还在来：说明不了集群里的还在不在来", gone(func(w *steadyWorld) {
		for _, n := range w.names {
			w.rate[n] = 0
		}
		w.also = func(otel *cluster.OTelSnapshot) {
			for _, name := range []string{"ledger", "stock"} {
				otel.APMServices = append(otel.APMServices, apm.APMService{Namespace: "_outside.shop", Name: name, SpanCount: 900, AvgDurationMs: 9, P95Ms: 9, P99Ms: 9, LatestSpanUnixNano: w.at.Add(-time.Second).UnixNano()})
			}
		}
	}), "map[]")
	want(t, "跑着的机器没有声音了：另有机器自己的事件", gone(func(w *steadyWorld) { w.around.OnQuietMachine = func(e string) bool { return e == keyOf("orders") } }), "map[]")
	want(t, "那台机器上只跑着别的服务", gone(func(w *steadyWorld) { w.around.OnQuietMachine = func(e string) bool { return e == keyOf("front") } }), "map[orders:[2]]")
	released := func(w *steadyWorld) {
		w.around.NewPods = func(e string, _, _ time.Time) bool { return e == keyOf("orders") }
	}
	want(t, "只剩一成", gone(func(w *steadyWorld) { w.rate["orders"] = 0.3 }), "map[orders:[2]]")
	want(t, "刚发布过，之后只剩一成", gone(func(w *steadyWorld) { w.rate["orders"] = 0.3; released(w) }), "map[]")
	want(t, "刚发布过，之后一个都没有", gone(released), "map[orders:[2]]")
}

// 采集器断十二分钟、通两分钟，反复几次：请求少的服务在通的那两分钟里还没来得及有请求，不算归零
func TestAround_CollectorComesAndGoes(t *testing.T) {
	w := newSteadyWorld("orders", "other")
	w.pass(70 * time.Minute)
	for range 5 {
		w.rate["orders"], w.rate["other"] = 0, 0
		want(t, "断着", w.pass(12*time.Minute), "map[]")
		w.rate["other"] = 3
		want(t, "通了，另一个先有请求", w.pass(time.Minute), "map[]")
		w.rate["orders"] = 3
		want(t, "通了", w.pass(time.Minute), "map[]")
	}
	want(t, "一直通着", w.pass(time.Hour), "map[]")
}

// 一直没好的不会因为看久了就当成平时：慢了三十个小时，一直在报；好了才停。主控重启之后也一样
func TestWorse_IsNotLearnedAsUsual(t *testing.T) {
	w := newSteadyWorld("orders")
	w.pass(70 * time.Minute)
	w.ms["orders"] = 260
	w.pass(20 * time.Minute)
	since := w.at.Add(-20 * time.Minute)
	slow := *w.hour // 之后的每个小时都是坏的
	slow.Services = []apm.HourService{w.hour.Services[0]}
	slow.Services[0].Latency, _ = apm.EncodeLatencyCounts([]uint16{apm.LatencyBucketOf(260e6), apm.LatencyBucketOf(520e6)}, []uint64{10000, 800})
	slow.Services[0].MaxNs = 550e6
	w.tracker.reader = brokenSince{w, since, &slow}
	w.tracker.clusters["east"].hours.reader = w.tracker.reader
	for h := range 30 {
		if got := fmt.Sprint(w.pass(time.Hour)); got != "map[orders:[1]]" {
			t.Fatalf("第 %d 个小时：%s", h+1, got)
		}
	}
	w.tracker = NewTracker(w.tracker.reader) // 主控重启
	w.tracker.Resume("east", keyOf("orders"), aiops.MetricSustainedLatency, nil, since)
	want(t, "重启后第一轮", w.pass(simSlot), "map[orders:[1]]")
	want(t, "重启一小时后", w.pass(time.Hour), "map[orders:[1]]")
	w.ms["orders"] = 100
	want(t, "好了", w.pass(15*time.Minute), "map[]")
}

// brokenSince 从 since 所在的小时起，存着的都是坏的
type brokenSince struct {
	w     *steadyWorld
	since time.Time
	slow  *cluster.ServicesHour
}

func (b brokenSince) ServicesHour(c context.Context, id string, hour time.Time) (*cluster.ServicesHour, error) {
	if h, err := (simHoursAlways{b.w}).ServicesHour(c, id, hour); h == nil || err != nil || hour.Add(time.Hour).Before(b.since) {
		return h, err
	}
	return b.slow, nil
}

// 两百个服务：平时每份快照多花多少；换了小时要重新读平时的那一次另算
func BenchmarkObserve200(b *testing.B) {
	names := make([]string, 200)
	for i := range names {
		names[i] = fmt.Sprintf("svc-%03d", i)
	}
	w, rng := newSteadyWorld(names...), rand.New(rand.NewPCG(1, 1))
	buckets, counts := []uint16{}, []uint64{}
	for i := range 90 { // 与真的一样宽的分布
		buckets, counts = append(buckets, uint16(300+i)), append(counts, uint64(1+rng.IntN(200)))
	}
	encoded, _ := apm.EncodeLatencyCounts(buckets, counts)
	for i := range w.hour.Services {
		w.hour.Services[i].Latency = encoded
	}
	w.pass(90 * time.Minute)
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		w.pass(simSlot)
	}
}

// 主控刚启动的第一份快照：两百个服务的平时都要从头算（二十多个小时的统计）
func BenchmarkFirstLook200(b *testing.B) {
	names := make([]string, 200)
	for i := range names {
		names[i] = fmt.Sprintf("svc-%03d", i)
	}
	w := newSteadyWorld(names...)
	w.pass(20 * time.Minute)
	for b.Loop() {
		w.tracker = NewTracker(simHoursAlways{w})
		w.pass(simSlot)
	}
}

package sustained

import (
	"context"
	"fmt"
	"math"
	"runtime"
	"slices"
	"testing"
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/model/apm"
	"AtlHyper/model/cluster"
)

// latencyAround 中位数 median、对数标准差 sigma 的 n 个请求的耗时分布
func latencyAround(median, sigma float64, n int) apm.RequestStats {
	bins := [simBins]float64{}
	for i := range n {
		q := (float64(i) + 0.5) / float64(n)
		ms := median * math.Exp(sigma*math.Sqrt2*math.Erfinv(2*q-1))
		bins[min(max(int(math.Log(ms/0.1)/binStep), 0), simBins-1)]++
	}
	counts := map[uint16]uint64{}
	for i, c := range bins {
		if c > 0 {
			counts[apm.LatencyBucketOf(uint64(binMs(i)*1e6))] += uint64(c)
		}
	}
	var buckets []uint16
	var each []uint64
	for b := range uint16(math.MaxUint16) {
		if c := counts[b]; c > 0 {
			buckets, each = append(buckets, b), append(each, c)
		}
	}
	encoded, _ := apm.EncodeLatencyCounts(buckets, each)
	return apm.RequestStats{Count: int64(n), MinNs: 1, MaxNs: 1e14, Latency: encoded}
}

func usualLike(median, sigma, failing float64) *usualOperation {
	u, s := &usualOperation{requests: 20000}, latencyAround(median, sigma, 20000)
	_ = u.latency.Add(s.Latency, s.MinNs, s.MaxNs)
	u.failed = failing * u.requests
	return u
}

func nowLike(name string, n, median, sigma, failing float64, usual *usualOperation) operation {
	return operation{name: name, usual: usual, now: reading{n: n, errs: n * failing, p50: median, p95: median * math.Exp(z95*sigma), p99: median * math.Exp(z99*sigma)}}
}

// seldom 平时只见过 seen 这几次（各多少毫秒）的接口，现在来了 n 个、中位数 median
func seldom(name string, n, median float64, seen ...float64) operation {
	was := &usualOperation{requests: float64(len(seen))}
	for _, ms := range seen {
		encoded, _ := apm.EncodeLatencyCounts([]uint16{apm.LatencyBucketOf(uint64(ms * 1e6))}, []uint64{1})
		_ = was.latency.Add(encoded, uint64(ms*1e6), uint64(ms*1e6))
	}
	op := nowLike(name, n, median, 0.12, 0, nil)
	op.remember(was, minHour)
	return op
}

func TestMixture_WhoIsToBlame(t *testing.T) {
	items, login, hook := usualLike(40, 0.5, 0.001), usualLike(900, 0.35, 0.002), usualLike(40, 0.5, 0.2)
	const line, errorLine = 150.0, 0.03
	for _, tc := range []struct {
		name          string
		operations    []operation
		slow, failing bool // 算不算只是换了一批接口
		worst         string
	}{
		{"登录多了，各接口照旧", []operation{nowLike("items", 6000, 40, 0.5, 0.001, items), nowLike("login", 4000, 900, 0.35, 0.002, login)}, true, true, ""},
		{"都比平时慢一成：不算", []operation{nowLike("items", 6000, 44, 0.5, 0.001, items), nowLike("login", 4000, 990, 0.35, 0.002, login)}, true, true, ""},
		{"占百分之六的接口慢了八倍", []operation{nowLike("items", 9300, 40, 0.5, 0.001, items), nowLike("search", 600, 320, 0.5, 0.001, items), nowLike("login", 100, 900, 0.35, 0.002, login)}, false, true, "search"},
		{"登录多了，占一成的接口也慢了", []operation{nowLike("items", 6000, 40, 0.5, 0.001, items), nowLike("search", 1000, 600, 0.5, 0.001, items), nowLike("login", 3000, 900, 0.35, 0.002, login)}, false, true, "search"},
		{"回调多了，它平时就失败两成", []operation{nowLike("items", 6000, 40, 0.5, 0.001, items), nowLike("hook", 4000, 40, 0.5, 0.2, hook)}, true, true, ""},
		{"回调多了，它自己也失败得更多", []operation{nowLike("items", 6000, 40, 0.5, 0.001, items), nowLike("hook", 4000, 40, 0.5, 0.45, hook)}, true, false, ""},
		{"很少用的慢接口多了，和见过的那两次差不多快", []operation{nowLike("items", 95, 46, 0.3, 0.001, items), seldom("login", 5, 540, 400, 670)}, true, true, ""},
		{"很少用的慢接口多了，比见过的那两次慢了三倍", []operation{nowLike("items", 95, 46, 0.3, 0.001, items), seldom("login", 6, 1700, 400, 540)}, false, true, "login"},
		{"很少用、见过的那一次很快，现在慢", []operation{nowLike("items", 95, 46, 0.3, 0.001, items), seldom("login", 6, 540, 50)}, false, true, "login"},
		{"没见过的接口慢：分不清，照报", []operation{nowLike("items", 6000, 40, 0.5, 0.001, items), nowLike("report", 4000, 900, 0.35, 0.1, nil)}, false, false, "report"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			m := &mixture{operations: tc.operations}
			for _, op := range m.operations {
				m.n += op.now.n
			}
			slow := m.slower(line)
			if got := slow.byMix(slowShare); got != tc.slow {
				t.Errorf("慢：得 %v（一共 %.3f，真的 %.3f）", got, slow.all, slow.real)
			}
			if failing := m.failing(); failing.byMix(errorLine) != tc.failing {
				t.Errorf("失败：得 %v（一共 %.3f，真的 %.3f）", !tc.failing, failing.all, failing.real)
			}
			if !tc.slow && (slow.worst == nil || slow.worst.name != tc.worst) {
				t.Errorf("该指 %s，得 %+v", tc.worst, slow.worst)
			}
		})
	}
	m := &mixture{n: 10000, operations: []operation{nowLike("items", 6000, 40, 0.5, 0.001, items), nowLike("login", 4000, 900, 0.35, 0.002, login)}}
	if p99 := m.p99(); p99 < 1500 || p99 > 2100 { // 登录占四成：整个服务的 P99 是登录的 P97.5
		t.Errorf("照平时的样子重算 P99 得 %.0f 毫秒", p99)
	}
}

// manyOperations 每小时每个服务都有这么多个接口
type manyOperations struct {
	simHoursAlways
	services, each, asked int
	row                   apm.RequestStats
	apart                 bool // 每一行各有自己的耗时分布，不共用一份（量内存时）
}

func (m *manyOperations) OperationsHour(_ context.Context, _ string, hour time.Time) ([]apm.HourOperation, bool, error) {
	m.asked++
	var rows []apm.HourOperation
	for s := range m.services {
		for o := range m.each {
			if m.apart {
				m.row.Latency = slices.Clone(m.row.Latency)
			}
			rows = append(rows, apm.HourOperation{Hour: hour.Unix(), Service: fmt.Sprintf("app-%d", s), Namespace: "shop", Environment: "prod", Operation: fmt.Sprintf("GET /items/%d", o), RequestStats: m.row})
		}
	}
	return rows, true, nil
}

// 接口的统计只在有服务过了线时才读，分几份快照读完，读过的不重复读，没人用了就丢
func TestOperationHours_ReadInPieces(t *testing.T) {
	m := &manyOperations{services: 2, each: 3, row: latencyAround(40, 0.5, 100)}
	h := newHourStore("east", m)
	tr, now := &track{key: keyOf("app-1")}, simEpoch.Add(simStart+10*time.Hour)
	c := &clusterTrack{hours: h}
	for round := 1; round <= 5; round++ {
		h.operations.nextRound(now)
		got, _ := c.usualOperations(tr, hoursLike(now, now, nil), now)
		if ready := round >= 4; (got != nil) != ready || m.asked > round*operationHoursPerRound {
			t.Fatalf("第 %d 份：读好了 = %v，问过 %d 次", round, got != nil, m.asked)
		}
		now = now.Add(30 * time.Second)
	}
	all, _ := c.usualOperations(tr, hoursLike(now, now, nil), now)
	if u := all["GET /items/1"]; u == nil || u.requests != 2400 || m.asked != 24 {
		t.Errorf("二十四个小时合起来：得 %+v，问过 %d 次", u, m.asked)
	}
	// 各接口和自己平时比的那一份另算，不占上面的
	h.operations.nextRound(now)
	for back := range operationHoursPerRound {
		if _, _, waiting := h.operationsAt(simEpoch.Add(time.Duration(back)*time.Hour), keyOf("app-1"), now, &h.operations.ownLeft); waiting {
			t.Fatalf("第 %d 个就不让读了", back)
		}
	}
	if h.operations.left != operationHoursPerRound || h.operations.ownLeft != 0 {
		t.Errorf("还能读 %d、%d 个", h.operations.left, h.operations.ownLeft)
	}
	h.operations.nextRound(now.Add(time.Hour))
	if len(h.operations.hours) != 0 {
		t.Errorf("一个小时没人用，还留着 %d 个小时", len(h.operations.hours))
	}
}

// 刚过去的那个小时还没备好：过一分钟再问，备好了就用得上；没备好的不占份额
func TestOperationHours_AsksAgain(t *testing.T) {
	c := newSimCluster(t, shopWithLogin(0.04))
	h, hour := newHourStore("east", c), c.now.Truncate(time.Hour)
	c.now = hour.Add(time.Hour + 5*time.Minute)
	h.operations.nextRound(c.now)
	if _, known, _ := h.operationsAt(hour, keyOf("cart"), c.now, &h.operations.left); known || h.operations.left != operationHoursPerRound {
		t.Errorf("还没备好：known=%v，还能读 %d 个", known, h.operations.left)
	}
	c.now = c.now.Add(6 * time.Minute)
	h.operations.nextRound(c.now)
	if rows, known, _ := h.operationsAt(hour, keyOf("cart"), c.now, &h.operations.left); !known || len(rows) != 3 {
		t.Errorf("备好了：known=%v，%d 行", known, len(rows))
	}
}

// 不当平时的几段按信号不同（错误率坏的那几个小时，延迟是好的）：同一刻钟里先后问，各拿各的平时
func TestUsualOperations_EachSignalItsOwn(t *testing.T) {
	m := &manyOperations{services: 2, each: 1, row: latencyAround(40, 0.5, 100)}
	h := newHourStore("east", m)
	h.operations.left = 100
	tr, now := &track{key: keyOf("app-1")}, simEpoch.Add(simStart+10*time.Hour)
	c := &clusterTrack{hours: h}
	requests := func(bad []span) float64 {
		all, _ := c.usualOperations(tr, hoursLike(now, now, bad), now)
		one := all["GET /items/0"]
		if one == nil {
			return 0
		}
		return one.requests
	}
	broken := []span{{from: now.Add(-3 * time.Hour), to: now}}
	all, without := requests(nil), requests(broken)
	if all != 2400 || without >= all {
		t.Errorf("去掉坏的三小时之后：%.0f 个请求，全算是 %.0f 个", without, all)
	}
	if again := requests(nil); again != all {
		t.Errorf("再问一次：%.0f，应是 %.0f", again, all)
	}
	if _, _ = c.usualOperations(tr, hoursLike(now, now, broken), now); len(tr.mixes) != 2 {
		t.Errorf("各记一份：记了 %d 份", len(tr.mixes))
	}
}

// 接口到了上限（5000 个）的集群：一份快照记下各接口、一个过了线的服务重算一遍要多久
func BenchmarkMix_FiveThousandOperations(b *testing.B) {
	otel := &cluster.OTelSnapshot{}
	for i := range 5000 {
		otel.APMOperations = append(otel.APMOperations, apm.OperationStats{ServiceName: fmt.Sprintf("app-%d", i%50), Namespace: "shop", Environment: "prod", OperationName: fmt.Sprintf("GET /items/%d", i/50), SpanCount: 100, P50Ms: 40, P95Ms: 90, P99Ms: 130})
	}
	m := &manyOperations{services: 50, each: 100, row: latencyAround(40, 0.5, 100), apart: true}
	c, now := &clusterTrack{hours: newHourStore("east", m)}, simEpoch.Add(simStart+10*time.Hour)
	tr := &track{key: keyOf("app-1"), ring: ring{{at: now, n: 10000}}}
	c.hours.operations.left = 100
	c.noteOperations(otel, now)
	held := func() uint64 {
		var stats runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&stats)
		return stats.HeapAlloc
	}
	before := held()
	_, _ = c.usualOperations(tr, hoursLike(now, now, nil), now)
	kept := float64(held()-before) / (1 << 20) // 读过的几个小时留着占多少
	defer func() { b.ReportMetric(kept, "MiB-kept") }()
	for b.Loop() {
		c.noteOperations(otel, now)
		if c.mixOf(tr, now, now) == nil {
			b.Fatal("没算出来")
		}
	}
}

// 各接口的统计一直查不到、沿用着上一份：几分钟内照用；再久的说的是出事之前的占比，当成不知道由哪些接口组成
func TestNoteOperations_ReusedTooLong(t *testing.T) {
	now, key := simEpoch.Add(simStart+10*time.Hour), keyOf("app-0")
	for reused, want := range map[time.Duration]bool{0: true, 5 * time.Minute: true, 6 * time.Minute: false} {
		otel := &cluster.OTelSnapshot{APMOperations: []apm.OperationStats{{ServiceName: "app-0", Namespace: "shop", Environment: "prod", OperationName: "GET /items/0", SpanCount: 100, P50Ms: 40, P95Ms: 90, P99Ms: 130}}}
		if reused > 0 {
			otel.StaleSignals = []cluster.StaleKind{{Kind: cluster.OTelSignalAPMOperations, LastSuccessAt: now.Add(-reused)}}
		}
		c := &clusterTrack{hours: newHourStore("east", &manyOperations{services: 1, each: 1, row: latencyAround(40, 0.5, 100)}),
			tracks: map[string]*track{key: {key: key, ring: ring{{at: now, n: 100}}}}}
		c.hours.operations.left = 100
		c.noteOperations(otel, now)
		if got := c.mixAt(key, now, now) != nil; got != want {
			t.Errorf("沿用 %s：知道由哪些接口组成 = %v，应为 %v", reused, got, want)
		}
	}
}

// 上一次说得出主要是哪个接口、这一次没过线没有重算的：还是它，数换成现在的；这一刻一个请求都没有的留着上一次的数
func TestStillBlamed(t *testing.T) {
	usual := 180.0
	was := &aiops.WorseOperation{Name: "GET /orders", SharePercent: 40, Now: 1900, Usual: &usual}
	tr := &track{key: keyOf("app-1"), ring: ring{{n: 1000}}}
	c := &clusterTrack{operations: map[string][]*apm.OperationStats{tr.key: {{OperationName: "GET /orders", SpanCount: 200, P95Ms: 1200}, {OperationName: "GET /cart", SpanCount: 800, P95Ms: 40}}}}
	if got := c.stillBlamed(tr, KindLatency, was); got.Name != "GET /orders" || got.Now != 1200 || got.SharePercent != 20 || *got.Usual != 180 {
		t.Errorf("换成现在的数：%+v", got)
	}
	c.operations[tr.key][0].SpanCount = 0
	if got := c.stillBlamed(tr, KindLatency, was); got != was {
		t.Errorf("这一刻没有请求：%+v", got)
	}
	if got := c.stillBlamed(tr, KindLatency, nil); got != nil {
		t.Errorf("上一次也说不出：%+v", got)
	}
}

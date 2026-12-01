package query

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/apm"
)

// 服务自己上报的运行时指标（协程、内存、回收停顿、连接池）。指标名只认 model_v3/apm 的统一名清单。

const (
	// runtimeBuckets 一段时间分成大约多少个点
	runtimeBuckets = 60
	// minRuntimeStep 最短一个点多久（应用一般 15 秒报一次）
	minRuntimeStep = 15
	// maxRuntimeRows / maxRuntimeHistRows 两条查询各最多读多少行（dev / prod 共用 ClickHouse）
	maxRuntimeRows     = 20000
	maxRuntimeHistRows = 2000
	// 直方图的累计方式（OTLP 的 AggregationTemporality）
	temporalityDelta = 1
)

type runtimeRepository struct {
	client sdk.ClickHouseClient
}

// NewRuntimeQueryRepository 创建运行时指标查询仓库
func NewRuntimeQueryRepository(client sdk.ClickHouseClient) repository.RuntimeQueryRepository {
	return &runtimeRepository{client: client}
}

// runtimeStep 时间范围 / runtimeBuckets，至少 minRuntimeStep 秒
func runtimeStep(since time.Duration, start, end string) int {
	step := int(math.Ceil(float64(traceTimeSec(since, start, end)) / runtimeBuckets))
	if step < minRuntimeStep {
		step = minRuntimeStep
	}
	return step
}

func metricNames(sources []apm.RuntimeSource) []any {
	seen := map[string]bool{}
	var out []any
	for _, s := range sources {
		if !seen[s.Name] {
			seen[s.Name] = true
			out = append(out, s.Name)
		}
	}
	return out
}

func placeholders(n int) string {
	return strings.TrimSuffix(strings.Repeat("?, ", n), ", ")
}

// runtimeWhere 服务、指标名、时间、（可选）命名空间
func runtimeWhere(service, namespace string, names []any, since time.Duration, start, end string) (string, []any) {
	conds := []string{"ServiceName = ?", "MetricName IN (" + placeholders(len(names)) + ")"}
	args := append([]any{service}, names...)
	timeConds, timeArgs := traceTimeCondition("TimeUnix", since, start, end)
	conds = append(conds, timeConds...)
	args = append(args, timeArgs...)
	if namespace != "" {
		conds = append(conds, serviceNamespaceExpr("")+" = ?")
		args = append(args, namespace)
	}
	return strings.Join(conds, " AND "), args
}

// 一条序列 = 同一个 Pod、同一组属性
const runtimeSeriesKey = "cityHash64(mapKeys(Attributes), mapValues(Attributes))"

// GetRuntime 一个服务的运行时指标：各 Pod 合计的每个时间点，与直方图在整个时间范围里的分位数
func (r *runtimeRepository) GetRuntime(ctx context.Context, service, namespace string, since time.Duration, start, end string) (*apm.RuntimeData, error) {
	if service == "" {
		return nil, fmt.Errorf("service 必填")
	}
	step := runtimeStep(since, start, end)
	where, args := runtimeWhere(service, namespace, metricNames(apm.RuntimeSumSources), since, start, end)
	q := fmt.Sprintf(`
		SELECT toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS b, MetricName,
		       ResourceAttributes['k8s.pod.name'] AS pod, any(Attributes) AS attrs, argMax(Value, TimeUnix) AS v
		FROM otel_metrics_sum
		WHERE %s
		GROUP BY b, MetricName, pod, %s
		ORDER BY b
		LIMIT %d`, step, where, runtimeSeriesKey, maxRuntimeRows)
	rows, err := r.client.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("查运行时指标: %w", err)
	}
	var samples []runtimeSample
	for rows.Next() {
		var s runtimeSample
		if err := rows.Scan(&s.at, &s.name, &s.pod, &s.attrs, &s.value); err != nil {
			rows.Close()
			return nil, fmt.Errorf("读运行时指标: %w", err)
		}
		samples = append(samples, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	hWhere, hArgs := runtimeWhere(service, namespace, metricNames(apm.RuntimeHistogramSources), since, start, end)
	hq := fmt.Sprintf(`
		SELECT MetricName, any(Attributes) AS attrs, any(AggregationTemporality) AS temp,
		       argMin(BucketCounts, TimeUnix) AS first, argMax(BucketCounts, TimeUnix) AS last,
		       sumForEach(BucketCounts) AS total, argMax(ExplicitBounds, TimeUnix) AS bounds
		FROM otel_metrics_histogram
		WHERE %s
		GROUP BY MetricName, ResourceAttributes['k8s.pod.name'], %s
		LIMIT %d`, hWhere, runtimeSeriesKey, maxRuntimeHistRows)
	hrows, err := r.client.Query(ctx, hq, hArgs...)
	if err != nil {
		return nil, fmt.Errorf("查运行时直方图: %w", err)
	}
	defer hrows.Close()
	var hists []runtimeHist
	for hrows.Next() {
		var h runtimeHist
		if err := hrows.Scan(&h.name, &h.attrs, &h.temporality, &h.first, &h.last, &h.total, &h.bounds); err != nil {
			return nil, fmt.Errorf("读运行时直方图: %w", err)
		}
		hists = append(hists, h)
	}
	if err := hrows.Err(); err != nil {
		return nil, err
	}
	out := aggregateRuntime(samples, hists)
	out.StepSeconds = step
	return out, nil
}

type runtimeSample struct {
	at    time.Time
	name  string
	pod   string
	attrs map[string]string
	value float64
}

type runtimeHist struct {
	name        string
	attrs       map[string]string
	temporality int32
	first, last []uint64
	total       []uint64
	bounds      []float64
}

// sourceOf 这个底层序列对到哪个统一名（按指标名与筛选属性）；对不上为 nil
func sourceOf(sources []apm.RuntimeSource, name string, attrs map[string]string) *apm.RuntimeSource {
	for i := range sources {
		s := &sources[i]
		if s.Name == name && (s.Attr == "" || attrs[s.Attr] == s.Value) {
			return s
		}
	}
	return nil
}

// aggregateRuntime 按统一名（连接池按池）合计各 Pod 的值，直方图合并后算分位数；语言看出现了哪一组
func aggregateRuntime(samples []runtimeSample, hists []runtimeHist) *apm.RuntimeData {
	out := &apm.RuntimeData{Pods: []string{}, Series: []apm.RuntimeSeries{}, Quantiles: []apm.RuntimeQuantile{}}
	type seriesKey struct{ metric, pool string }
	sums := map[seriesKey]map[time.Time]float64{}
	pods := map[string]bool{}
	langs := map[string]bool{}
	for _, s := range samples {
		src := sourceOf(apm.RuntimeSumSources, s.name, s.attrs)
		if src == nil {
			continue
		}
		k := seriesKey{src.Unified, ""}
		if src.PoolAttr != "" {
			k.pool = s.attrs[src.PoolAttr]
		}
		if sums[k] == nil {
			sums[k] = map[time.Time]float64{}
		}
		sums[k][s.at.UTC()] += s.value * src.Scale
		if s.pod != "" {
			pods[s.pod] = true
		}
		if src.Lang != "" {
			langs[src.Lang] = true
		}
	}
	for k, byTime := range sums {
		ser := apm.RuntimeSeries{Metric: k.metric, Pool: k.pool, Points: make([]apm.RuntimeValue, 0, len(byTime))}
		for at, v := range byTime {
			ser.Points = append(ser.Points, apm.RuntimeValue{At: at, Value: v})
		}
		sort.Slice(ser.Points, func(i, j int) bool { return ser.Points[i].At.Before(ser.Points[j].At) })
		out.Series = append(out.Series, ser)
	}
	sort.Slice(out.Series, func(i, j int) bool {
		if out.Series[i].Metric != out.Series[j].Metric {
			return out.Series[i].Metric < out.Series[j].Metric
		}
		return out.Series[i].Pool < out.Series[j].Pool
	})

	type merged struct {
		counts []uint64
		bounds []float64
		scale  float64
	}
	hm := map[seriesKey]*merged{}
	for _, h := range hists {
		src := sourceOf(apm.RuntimeHistogramSources, h.name, h.attrs)
		if src == nil {
			continue
		}
		if src.Lang != "" {
			langs[src.Lang] = true
		}
		delta := histogramDelta(h)
		k := seriesKey{src.Unified, ""}
		if src.PoolAttr != "" {
			k.pool = h.attrs[src.PoolAttr]
		}
		m := hm[k]
		if m == nil {
			m = &merged{counts: make([]uint64, len(delta)), bounds: h.bounds, scale: src.Scale}
			hm[k] = m
		}
		if len(delta) != len(m.counts) {
			continue // 桶的划分不同的序列合不到一起：不猜
		}
		for i, c := range delta {
			m.counts[i] += c
		}
	}
	for k, m := range hm {
		var n uint64
		for _, c := range m.counts {
			n += c
		}
		if n == 0 {
			continue
		}
		out.Quantiles = append(out.Quantiles, apm.RuntimeQuantile{
			Metric: k.metric, Pool: k.pool, Count: n,
			P95: histogramQuantile(m.counts, m.bounds, 0.95) * m.scale,
			P99: histogramQuantile(m.counts, m.bounds, 0.99) * m.scale,
		})
	}
	sort.Slice(out.Quantiles, func(i, j int) bool {
		return out.Quantiles[i].Metric+out.Quantiles[i].Pool < out.Quantiles[j].Metric+out.Quantiles[j].Pool
	})
	for p := range pods {
		out.Pods = append(out.Pods, p)
	}
	sort.Strings(out.Pods)
	switch {
	case langs[apm.RuntimeLangGo]:
		out.Language = apm.RuntimeLangGo
	case langs[apm.RuntimeLangJVM]:
		out.Language = apm.RuntimeLangJVM
	}
	return out
}

// histogramDelta 时间范围里新增的计数：增量型把各点加起来；累计型取最后减最初（中途重启、计数归零时取最后）
func histogramDelta(h runtimeHist) []uint64 {
	if h.temporality == temporalityDelta {
		return h.total
	}
	if len(h.first) != len(h.last) {
		return h.last
	}
	out := make([]uint64, len(h.last))
	for i := range h.last {
		if h.last[i] < h.first[i] {
			return h.last
		}
		out[i] = h.last[i] - h.first[i]
	}
	return out
}

// histogramQuantile 在桶内线性插值（第 i 个桶是 (bounds[i-1], bounds[i]]；最后一个桶没有上界，取它的下界）
func histogramQuantile(counts []uint64, bounds []float64, q float64) float64 {
	var total uint64
	for _, c := range counts {
		total += c
	}
	if total == 0 || len(counts) == 0 {
		return 0
	}
	rank := q * float64(total)
	var cum float64
	for i, c := range counts {
		prev := cum
		cum += float64(c)
		if cum < rank {
			continue
		}
		lower := 0.0
		if i > 0 && i-1 < len(bounds) {
			lower = bounds[i-1]
		}
		if i >= len(bounds) {
			return lower
		}
		upper := bounds[i]
		if c == 0 {
			return upper
		}
		return lower + (upper-lower)*(rank-prev)/float64(c)
	}
	if len(bounds) > 0 {
		return bounds[len(bounds)-1]
	}
	return 0
}

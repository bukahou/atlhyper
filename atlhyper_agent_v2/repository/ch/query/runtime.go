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
	// runtimePodStale 一个 Pod 最后一次上报离时刻多近才算那时还在报（应用一般 15–60 秒报一次）
	runtimePodStale = 2 * time.Minute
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
func runtimeWhere(service string, scope apm.ServiceScope, names []any, since time.Duration, start, end string) (string, []any) {
	conds := []string{"ServiceName = ?", "MetricName IN (" + placeholders(len(names)) + ")"}
	args := append([]any{service}, names...)
	timeConds, timeArgs := traceTimeCondition("TimeUnix", since, start, end)
	conds = append(conds, timeConds...)
	args = append(args, timeArgs...)
	if scope.Namespace != "" {
		conds = append(conds, serviceNamespaceExpr("")+" = ?")
		args = append(args, scope.Namespace)
	}
	if scope.Env != nil {
		conds = append(conds, envExpr("")+" = ?")
		args = append(args, *scope.Env)
	}
	return strings.Join(conds, " AND "), args
}

// 一条序列 = 同一个 Pod、同一组属性
const runtimeSeriesKey = "cityHash64(mapKeys(Attributes), mapValues(Attributes))"

// GetRuntime 一个服务的运行时指标：各 Pod 合计的每个时间点，与直方图在整个时间范围里的分位数
func (r *runtimeRepository) GetRuntime(ctx context.Context, service, namespace string, env *string, since time.Duration, start, end string) (*apm.RuntimeData, error) {
	if service == "" {
		return nil, fmt.Errorf("service 必填")
	}
	step := runtimeStep(since, start, end)
	scope := apm.ServiceScope{Namespace: namespace, Env: env}
	where, args := runtimeWhere(service, scope, metricNames(apm.RuntimeSumSources), since, start, end)
	// 每格每个 Pod 每条序列取这一格里最后一次上报的值与时刻；按时间倒序取，到了上限截掉的是最早的
	q := fmt.Sprintf(`
		SELECT toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS b, MetricName,
		       `+instanceExpr()+` AS pod, any(Attributes) AS attrs, argMax(Value, TimeUnix) AS v, max(TimeUnix) AS t
		FROM otel_metrics_sum
		WHERE %s
		GROUP BY b, MetricName, pod, %s
		ORDER BY b DESC
		LIMIT %d`, step, where, runtimeSeriesKey, maxRuntimeRows+1)
	rows, err := r.client.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("查运行时指标: %w", err)
	}
	var samples []runtimeSample
	for rows.Next() {
		var s runtimeSample
		if err := rows.Scan(&s.at, &s.name, &s.pod, &s.attrs, &s.value, &s.last); err != nil {
			rows.Close()
			return nil, fmt.Errorf("读运行时指标: %w", err)
		}
		samples = append(samples, s)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	samples, truncated := trimTruncatedRuntime(samples, maxRuntimeRows)

	hWhere, hArgs := runtimeWhere(service, scope, metricNames(apm.RuntimeHistogramSources), since, start, end)
	hq := fmt.Sprintf(`
		SELECT MetricName, any(Attributes) AS attrs, any(AggregationTemporality) AS temp,
		       argMin(BucketCounts, TimeUnix) AS first, argMax(BucketCounts, TimeUnix) AS last,
		       sumForEach(BucketCounts) AS total, argMax(ExplicitBounds, TimeUnix) AS bounds
		FROM otel_metrics_histogram
		WHERE %s
		GROUP BY MetricName, `+instanceExpr()+`, %s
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
	_, until := seriesBounds(since, start, end, time.Now())
	out := aggregateRuntimeAt(samples, hists, step, until)
	out.StepSeconds = step
	if truncated && len(out.Series) > 0 {
		from := time.Time{}
		for _, ser := range out.Series {
			if len(ser.Points) > 0 && (from.IsZero() || ser.Points[0].At.Before(from)) {
				from = ser.Points[0].At
			}
		}
		out.TruncatedFrom = &from
	}
	// 回收停顿画曲线：整段时间里有这一项时再按格查一次（Go 服务没有这一项，不多查）
	if hasHistogram(hists, apm.RuntimeGCPause) {
		ser, cut, err := r.quantileSeries(ctx, apm.RuntimeGCPause, service, scope, step, since, start, end)
		if err != nil {
			return nil, err
		}
		out.QuantileSeries = []apm.RuntimeSeries{ser}
		out.TruncatedFrom = laterOf(out.TruncatedFrom, cut)
	}
	return out, nil
}

// laterOf 两处各自截掉了更早的数据时，所有曲线都完整的起点取较晚的那个；没截的为 nil
func laterOf(a, b *time.Time) *time.Time {
	if a == nil {
		return b
	}
	if b != nil && b.After(*a) {
		return b
	}
	return a
}

type runtimeSample struct {
	at    time.Time // 所在的格
	last  time.Time // 这一格里这个 Pod 这条序列最后一次上报的时刻（为零时当作 at）
	name  string
	pod   string
	attrs map[string]string
	value float64
}

func (s runtimeSample) lastAt() time.Time {
	if s.last.IsZero() {
		return s.at
	}
	return s.last
}

// trimTruncatedRuntime 行按格从新到旧；多于 limit 行时只留前 limit 行，被截在中间的那一格不全，整格去掉
func trimTruncatedRuntime(newestFirst []runtimeSample, limit int) ([]runtimeSample, bool) {
	if len(newestFirst) <= limit {
		return newestFirst, false
	}
	cut := newestFirst[limit].at
	kept := newestFirst[:limit]
	for len(kept) > 0 && kept[len(kept)-1].at.Equal(cut) {
		kept = kept[:len(kept)-1]
	}
	return kept, true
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

// aggregateRuntime 同 aggregateRuntimeAt，时间窗终点取最后一次上报的时刻、格长取最短的一格
func aggregateRuntime(samples []runtimeSample, hists []runtimeHist) *apm.RuntimeData {
	var end time.Time
	for _, s := range samples {
		if t := s.lastAt(); t.After(end) {
			end = t
		}
	}
	return aggregateRuntimeAt(samples, hists, minRuntimeStep, end)
}

// aggregateRuntimeAt 按统一名（连接池按池）合计各 Pod 的值：每格只合计这一格末尾同时在报的 Pod（最后一次上报离这一格里
// 最晚的一次不超过 min(格长, runtimePodStale)），一格里先后存在的 Pod（发版、重启换了 Pod）不相加；
// 在上报的 Pod 只数时间窗终点 end 时还在报的。直方图合并后算分位数；语言看出现了哪一组
func aggregateRuntimeAt(samples []runtimeSample, hists []runtimeHist, step int, end time.Time) *apm.RuntimeData {
	out := &apm.RuntimeData{Pods: []string{}, Series: []apm.RuntimeSeries{}, Quantiles: []apm.RuntimeQuantile{}}
	type seriesKey struct{ metric, pool string }
	type podValue struct {
		value float64
		last  time.Time
	}
	perPod := map[seriesKey]map[time.Time]map[string]*podValue{}
	podLast := map[string]time.Time{}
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
		at := s.at.UTC()
		if perPod[k] == nil {
			perPod[k] = map[time.Time]map[string]*podValue{}
		}
		if perPod[k][at] == nil {
			perPod[k][at] = map[string]*podValue{}
		}
		pv := perPod[k][at][s.pod]
		if pv == nil {
			pv = &podValue{}
			perPod[k][at][s.pod] = pv
		}
		// 同一个 Pod 映到同一个统一名的几条序列（如 JVM 堆的几个内存池）相加
		pv.value += s.value * src.Scale
		if t := s.lastAt(); t.After(pv.last) {
			pv.last = t
		}
		if t := s.lastAt(); s.pod != "" && t.After(podLast[s.pod]) {
			podLast[s.pod] = t
		}
		if src.Lang != "" {
			langs[src.Lang] = true
		}
	}
	tol := time.Duration(step) * time.Second
	if tol > runtimePodStale {
		tol = runtimePodStale
	}
	sums := map[seriesKey]map[time.Time]float64{}
	for k, byTime := range perPod {
		sums[k] = map[time.Time]float64{}
		for at, pods := range byTime {
			var latest time.Time
			for _, pv := range pods {
				if pv.last.After(latest) {
					latest = pv.last
				}
			}
			for _, pv := range pods {
				if !pv.last.Before(latest.Add(-tol)) {
					sums[k][at] += pv.value
				}
			}
		}
	}
	pods := map[string]bool{}
	for p, last := range podLast {
		if !last.Before(end.Add(-runtimePodStale)) {
			pods[p] = true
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

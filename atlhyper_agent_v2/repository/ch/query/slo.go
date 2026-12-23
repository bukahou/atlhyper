package query

import (
	"context"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/slo"
)

var sloLog = logger.Module("SLO-CH")

// gaugeCounterDelta ClickHouse SQL: counter-reset-safe delta for Linkerd gauge counters.
// Reset detection: if peak > latest, a counter reset occurred within the window.
// Normal: latest - earliest; Reset: (peak - earliest) + latest.
const gaugeCounterDelta = `if(max(Value) > argMax(Value, TimeUnix),
    (max(Value) - argMin(Value, TimeUnix)) + argMax(Value, TimeUnix),
    argMax(Value, TimeUnix) - argMin(Value, TimeUnix))`

// CounterRateExpr 按 counter-reset-safe delta 除以时间跨度，得到 per-second rate。
// 使用场景：5min 等短窗口，reset 概率极低，单次 reset 处理足够。
// 对于长窗口（1d/7d/30d），应改用 lagInFrame 的 Prometheus 完整算法
// （参见 queryIngressSLO 的 countQuery）。
// 导出为包外可用，供 ch 包内 summary.go 等其他位置共享同一算法。
const CounterRateExpr = gaugeCounterDelta + ` /
    (toUnixTimestamp(argMax(TimeUnix, TimeUnix)) - toUnixTimestamp(argMin(TimeUnix, TimeUnix)))`

// sloRepository SLO 查询仓库
type sloRepository struct {
	client sdk.ClickHouseClient
}

// NewSLOQueryRepository 创建 SLO 查询仓库
func NewSLOQueryRepository(client sdk.ClickHouseClient) repository.SLOQueryRepository {
	return &sloRepository{client: client}
}

// ──────────────────────────────────────────────────────────────
// ListIngressSLO — 当前窗口
// ──────────────────────────────────────────────────────────────

// ListIngressSLO 查询入口 SLO：有请求的后端，与这段时间有样本、请求数没增加的后端（同一次查询）
func (r *sloRepository) ListIngressSLO(ctx context.Context, since time.Duration) ([]slo.IngressSLO, *slo.SLOWindowCoverage, error) {
	sec := sinceSeconds(since)
	filter := fmt.Sprintf("AND TimeUnix >= now() - INTERVAL %d SECOND", sec)
	items, coverage, err := r.queryIngressSLO(ctx, filter, sec)
	if err != nil {
		return nil, nil, err
	}
	// 数据有多久查不到时不拦着达标判断：主控按「不知道」照旧判
	if coverage.FirstAt, coverage.LastAt, err = r.sampleSpan(ctx, filter); err != nil {
		sloLog.Warn("查入口指标这段时间的起止失败", "err", err)
	}
	return items, coverage, nil
}

// sampleSpan 这段时间里入口指标最早与最晚的样本；没有样本时都为 nil
func (r *sloRepository) sampleSpan(ctx context.Context, timeFilter string) (first, last *time.Time, err error) {
	var from, to time.Time
	var samples uint64
	if err := r.client.QueryRow(ctx, buildIngressSpanQuery(timeFilter)).Scan(&from, &to, &samples); err != nil {
		return nil, nil, fmt.Errorf("query ingress sample span: %w", err)
	}
	if samples == 0 { // 没有行时 min / max 是 1970 年
		return nil, nil, nil
	}
	from, to = from.UTC(), to.UTC()
	return &from, &to, nil
}

// ListIngressSLOPrevious 查询上一周期的 Traefik 入口 SLO
// since 表示窗口大小，查询 [now-2*since, now-since) 的数据
func (r *sloRepository) ListIngressSLOPrevious(ctx context.Context, since time.Duration) ([]slo.IngressSLO, error) {
	sec := sinceSeconds(since)
	items, _, err := r.queryIngressSLO(ctx, fmt.Sprintf(
		"AND TimeUnix >= now() - INTERVAL %d SECOND AND TimeUnix < now() - INTERVAL %d SECOND",
		2*sec, sec), sec)
	return items, err
}

// queryIngressSLO 通用 Ingress SLO 查询（当前窗口 / 上一周期共用）
// timeFilter: 时间范围条件（不含 WHERE 前缀）
// windowSec: 窗口秒数（用于 RPS 计算）
// 返回有请求的后端，与这段时间有样本、请求数没增加的后端（coverage）
func (r *sloRepository) queryIngressSLO(ctx context.Context, timeFilter string, windowSec int64) ([]slo.IngressSLO, *slo.SLOWindowCoverage, error) {
	skips := newScanSkips("queryIngressSLO")
	defer skips.report()
	// ── 请求计数：按 {svc, code, method} 三维分组 ──
	// 每个组合是独立的累积计数器，必须在最细粒度计算 delta。
	//
	// 算法等价于 Prometheus rate()/increase() 的 counterCorrection 逻辑：
	// 用 lagInFrame 取相邻前一样本，对每对相邻样本：
	//   - v[i] >= v[i-1]: 正常递增，delta = v[i] - v[i-1]
	//   - v[i] <  v[i-1]: counter reset，delta = v[i]（reset 后从 0 开始）
	// 最后 sum 得到窗口内的总增量，正确处理任意次数的 reset。
	// lagInFrame 第三参数 Value 让首行 prevValue = 自身，首行 delta = 0。
	countQuery := buildIngressCountQuery(timeFilter)

	rows, err := r.client.Query(ctx, countQuery)
	if err != nil {
		return nil, nil, fmt.Errorf("query ingress counts: %w", err)
	}
	defer rows.Close()

	type svcData struct {
		totalReqs   int64
		totalErrors int64
		codes       map[string]int64
		methods     map[string]int64
	}
	svcMap := make(map[string]*svcData)
	sampled := make(map[string]bool) // 这段时间有样本的后端（含请求数没增加的）

	for rows.Next() {
		var ns, svc, class string
		var delta float64
		if err := rows.Scan(&ns, &svc, &class, &delta); err != nil {
			skips.add(err)
			continue
		}
		svcKey := slo.ServiceKey(ns, svc)
		if svcKey == "" {
			continue
		}
		sampled[svcKey] = true
		cnt := int64(delta)
		if cnt <= 0 {
			continue
		}
		d, ok := svcMap[svcKey]
		if !ok {
			d = &svcData{codes: make(map[string]int64), methods: make(map[string]int64)}
			svcMap[svcKey] = d
		}
		d.totalReqs += cnt
		// 契约用 status_class（"2"/"4"/"5"…）而非精确码：各 ingress 实现
		// 的粒度不同，契约取最小公分母。展示层把它渲染为 "2xx"/"5xx"。
		d.codes[class+"xx"] += cnt
		if isErrorStatusClass(class) {
			d.totalErrors += cnt
		}
	}

	// ── Histogram: 按 {svc, code, method} 分组，计算 delta 桶 ──
	// argMax/argMin(BucketCounts, TimeUnix) 取窗口内最新/最旧快照做差
	latencyQuery := buildIngressLatencyQuery(timeFilter)

	histMap := make(map[string]*svcHistogram)
	latencyRows, lerr := r.client.Query(ctx, latencyQuery)
	if lerr == nil && latencyRows != nil {
		defer latencyRows.Close()
		for latencyRows.Next() {
			// 每个 {实例, 服务} 一行；同一服务的多行由 addHistogramDelta 累加
			var inst, ns, svc string
			var bounds []float64
			var latest, earliest []uint64
			var sumLatest, sumEarliest float64
			var cntLatest, cntEarliest uint64
			if err := latencyRows.Scan(&inst, &ns, &svc, &bounds, &latest, &earliest,
				&sumLatest, &sumEarliest, &cntLatest, &cntEarliest); err != nil {
				continue
			}
			_ = inst
			svcKey := slo.ServiceKey(ns, svc)
			if svcKey == "" {
				continue
			}
			hist, ok := histMap[svcKey]
			if !ok {
				hist = &svcHistogram{}
				histMap[svcKey] = hist
			}
			addHistogramDelta(hist, bounds, latest, earliest, sumLatest, sumEarliest, cntLatest, cntEarliest)
		}
	}

	// ── 组装结果 ──
	duration := float64(windowSec)
	var result []slo.IngressSLO
	for key, d := range svcMap {
		item := slo.IngressSLO{
			ServiceKey:    key,
			DisplayName:   key,
			TotalRequests: d.totalReqs,
			TotalErrors:   d.totalErrors,
			RPS:           roundRPS(float64(d.totalReqs) / duration),
		}
		if d.totalReqs > 0 {
			item.SuccessRate = roundTo(float64(d.totalReqs-d.totalErrors)/float64(d.totalReqs)*100, 2)
			item.ErrorRate = roundTo(float64(d.totalErrors)/float64(d.totalReqs)*100, 2)
		}
		for code, cnt := range d.codes {
			item.StatusCodes = append(item.StatusCodes, slo.StatusCodeCount{Code: code, Count: cnt})
		}
		for method, cnt := range d.methods {
			item.Methods = append(item.Methods, slo.MethodCount{Method: method, Count: cnt})
		}
		if hist, ok := histMap[key]; ok {
			item.P50Ms, item.P90Ms, item.P95Ms, item.P99Ms, item.LatencyBuckets = histToLatency(hist)
			// 均值取自 Sum/Count（精确），而非从桶估算（受桶宽限制只能近似）
			item.AvgMs = histAvgMs(hist)
		}
		result = append(result, item)
	}
	if result == nil {
		result = []slo.IngressSLO{}
	}
	return result, idleCoverage(sampled, svcMap), nil
}

// idleCoverage 有样本、但这段时间请求数没增加的后端（不在 Current 里的那些）
func idleCoverage[V any](sampled map[string]bool, withRequests map[string]V) *slo.SLOWindowCoverage {
	idle := []string{}
	for key := range sampled {
		if _, ok := withRequests[key]; !ok {
			idle = append(idle, key)
		}
	}
	slices.Sort(idle)
	return &slo.SLOWindowCoverage{IdleBackends: idle}
}

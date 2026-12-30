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

// TwoSamples 有两次采样才算得出速率。按时刻数，不按行数：同一次采样可能重送而存了两行
const TwoSamples = "max(TimeUnix) > min(TimeUnix)"

// sloRepository SLO 查询仓库
type sloRepository struct {
	client   sdk.ClickHouseClient
	backends repository.BackendNameSource // nil = 没有接上：没带命名空间的后端名都认不出
}

// NewSLOQueryRepository 创建 SLO 查询仓库；backends 把入口写成一个拼起来的名字的后端对回服务
func NewSLOQueryRepository(client sdk.ClickHouseClient, backends repository.BackendNameSource) repository.SLOQueryRepository {
	return &sloRepository{client: client, backends: backends}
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

// ListIngressSLOPrevious 查询上一周期的入口 SLO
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
	rows, err := r.client.Query(ctx, buildIngressCountQuery(timeFilter))
	if err != nil {
		return nil, nil, fmt.Errorf("query ingress counts: %w", err)
	}
	defer rows.Close()

	type svcData struct {
		totalReqs   int64
		totalErrors int64
		codes       map[string]int64
	}
	keys := r.backendKeys(ctx)
	svcMap := make(map[string]*svcData)
	sampled := make(map[string]bool) // 这段时间有样本的后端（含请求数没增加的）

	for rows.Next() {
		var ns, svc, class string
		var delta float64
		if err := rows.Scan(&ns, &svc, &class, &delta); err != nil {
			skips.add(err)
			continue
		}
		svcKey, err := keys.of(ns, svc)
		if err != nil {
			return nil, nil, err
		}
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
			d = &svcData{codes: make(map[string]int64)}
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

	histMap := make(map[string]*svcHistogram)
	if err := readIngressHistograms(ctx, r.client, buildIngressLatencyQuery(timeFilter, latencySlot(windowSec)), nil, func(d durationIncrement) error {
		svcKey, err := keys.of(d.ns, d.svc)
		if err != nil || svcKey == "" {
			return err
		}
		if histMap[svcKey] == nil {
			histMap[svcKey] = &svcHistogram{}
		}
		histMap[svcKey].add(d)
		return nil
	}); err != nil {
		sloLog.Warn("查入口的耗时分布失败，这一次只有请求数", "err", err)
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
		if hist, ok := histMap[key]; ok {
			item.P50Ms, item.P90Ms, item.P95Ms, item.P99Ms, item.LatencyBuckets = histToLatency(hist)
			// 均值取自 Sum/Count（精确），而非从桶估算（受桶宽限制只能近似）
			item.AvgMs = histAvgMs(hist)
			item.LatencyCoarse = hist.buckets.Coarse()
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

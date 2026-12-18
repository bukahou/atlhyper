package query

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/probe"
)

// probeRowLimit 每条查询的行数上限（dev / prod 共用 ClickHouse，查询一律带时间范围与 LIMIT）
const probeRowLimit = 20000

// probeCertLookback 判断证书有没有续期的回看期（天数与 Master 下发的同一份）
const probeCertLookback = probe.CertRenewLookbackDays * 24 * time.Hour

// probeRoundSkew 同一轮探测导出的各个指标之间的时间差上限。
// OTel SDK 收集时每个指标各取一次当前时间，状态与耗时的时间戳差几微秒，不会完全相等；
// 两轮之间至少隔 30 秒（每个域名的间隔最短 30 秒），1 秒足以区分。
const probeRoundSkew = time.Second

// sameProbeRound 两个探测指标点是不是同一轮导出的
func sameProbeRound(a, b time.Time) bool {
	d := a.Sub(b)
	return d <= probeRoundSkew && d >= -probeRoundSkew
}

type probeRepository struct {
	client sdk.ClickHouseClient
}

// NewProbeQueryRepository 创建外部探测查询仓库
func NewProbeQueryRepository(client sdk.ClickHouseClient) repository.ProbeQueryRepository {
	return &probeRepository{client: client}
}

// probeWhere 探测指标的公共条件：走主键（ServiceName, MetricName）、限定时间；clusterID 为空时不分集群
func probeWhere(metric, clusterID string, since time.Duration) (string, []any) {
	where := fmt.Sprintf("ServiceName = ? AND MetricName = ? AND TimeUnix >= now() - INTERVAL %d SECOND", sinceSeconds(since))
	args := []any{ProbeServiceName, metric}
	if clusterID != "" {
		where += " AND " + resourceAttrExpr("", ProbeResourceCluster) + " = ?"
		args = append(args, clusterID)
	}
	return where, args
}

// probeRangeWhere 同 probeWhere，给了起止时按这一段（左闭右开）取
func probeRangeWhere(metric, clusterID string, rng repository.ProbeRange) (string, []any) {
	if rng.From.IsZero() || rng.To.IsZero() {
		return probeWhere(metric, clusterID, rng.Since)
	}
	where := "ServiceName = ? AND MetricName = ? AND TimeUnix >= ? AND TimeUnix < ?"
	args := []any{ProbeServiceName, metric, rng.From.UTC(), rng.To.UTC()}
	if clusterID != "" {
		where += " AND " + resourceAttrExpr("", ProbeResourceCluster) + " = ?"
		args = append(args, clusterID)
	}
	return where, args
}

func buildProbeAttemptsQuery(where string, attempts int) string {
	return fmt.Sprintf(`
		SELECT Attributes['%[1]s'] AS host, TimeUnix, Attributes['%[2]s'], Attributes['%[3]s'], Attributes['%[4]s'],
		       Attributes['%[5]s'], Attributes['%[6]s'], mapContains(Attributes, '%[6]s')
		FROM otel_metrics_gauge
		WHERE %[7]s
		ORDER BY host, TimeUnix DESC
		LIMIT %[8]d BY host
		LIMIT %[9]d`,
		ProbeAttrHost, ProbeAttrPath, ProbeAttrStatusCode, ProbeAttrErrorType, ProbeAttrServer, ProbeAttrContentType, where, attempts, probeRowLimit)
}

func buildProbePhasesQuery(where string) string {
	return fmt.Sprintf(`
		SELECT Attributes['%s'] AS host, Attributes['%s'] AS phase, max(TimeUnix) AS last_ts, argMax(Value, TimeUnix) AS v
		FROM otel_metrics_gauge
		WHERE %s
		GROUP BY host, phase
		LIMIT %d`,
		ProbeAttrHost, ProbeAttrPhase, where, probeRowLimit)
}

// buildProbeCertQuery 到期时间 = 记录时刻 + 剩余秒数；最近一次的与回看期内最早的
func buildProbeCertQuery(where string) string {
	return fmt.Sprintf(`
		SELECT Attributes['%s'] AS host,
		       argMax(toUnixTimestamp(TimeUnix) + Value, TimeUnix) AS not_after,
		       min(toUnixTimestamp(TimeUnix) + Value) AS min_not_after
		FROM otel_metrics_gauge
		WHERE %s
		GROUP BY host
		LIMIT %d`,
		ProbeAttrCertTarget, where, probeRowLimit)
}

// Latest 见 ProbeQueryRepository
func (r *probeRepository) Latest(ctx context.Context, clusterID string, since time.Duration, attempts int) ([]probe.HostLatest, error) {
	if attempts <= 0 {
		attempts = 1
	}
	skips := newScanSkips("probeLatest")
	defer skips.report()

	byHost := map[string]*probe.HostLatest{}
	latestAt := map[string]time.Time{}
	where, args := probeWhere(ProbeMetricStatus, clusterID, since)
	rows, err := r.client.Query(ctx, buildProbeAttemptsQuery(where, attempts), args...)
	if err != nil {
		return nil, fmt.Errorf("query probe attempts: %w", err)
	}
	for rows.Next() {
		var host, path, code, errType, server, contentType string
		var at time.Time
		var headersKnown bool
		if err := rows.Scan(&host, &at, &path, &code, &errType, &server, &contentType, &headersKnown); err != nil {
			skips.add(err)
			continue
		}
		h := byHost[host]
		if h == nil {
			h = &probe.HostLatest{Host: host, Attempts: []probe.Attempt{}}
			byHost[host] = h
			latestAt[host] = at
		}
		status, _ := strconv.Atoi(code) // 没收到回应时为空串 → 0
		h.Attempts = append(h.Attempts, probe.Attempt{At: at.UTC().Format(time.RFC3339), Path: path, StatusCode: status, ErrorType: errType,
			Server: server, ContentType: contentType, HeadersKnown: headersKnown})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read probe attempts: %w", err)
	}

	// 最近一次的各段耗时：只取与最近一次结果同一轮的点（失败的那次没走到的段不拿更早一次的值来凑）
	where, args = probeWhere(ProbeMetricDuration, clusterID, since)
	rows, err = r.client.Query(ctx, buildProbePhasesQuery(where), args...)
	if err != nil {
		return nil, fmt.Errorf("query probe phases: %w", err)
	}
	for rows.Next() {
		var host, phase string
		var at time.Time
		var v float64
		if err := rows.Scan(&host, &phase, &at, &v); err != nil {
			skips.add(err)
			continue
		}
		h := byHost[host]
		if h == nil || !sameProbeRound(at, latestAt[host]) {
			continue
		}
		setPhase(&h.Phases, &h.TotalMs, phase, v)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read probe phases: %w", err)
	}

	where, args = probeWhere(ProbeMetricCertLeft, clusterID, probeCertLookback)
	rows, err = r.client.Query(ctx, buildProbeCertQuery(where), args...)
	if err != nil {
		return nil, fmt.Errorf("query probe certs: %w", err)
	}
	for rows.Next() {
		var host string
		var notAfter, minNotAfter float64
		if err := rows.Scan(&host, &notAfter, &minNotAfter); err != nil {
			skips.add(err)
			continue
		}
		h := byHost[host]
		if h == nil {
			continue // 最近 since 内没有探测过的域名不列（证书数据是回看 3 天的）
		}
		h.CertNotAfter = unixText(notAfter)
		h.CertNotAfterMin = unixText(minNotAfter)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read probe certs: %w", err)
	}

	out := make([]probe.HostLatest, 0, len(byHost))
	for _, h := range byHost {
		out = append(out, *h)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Host < out[j].Host })
	return out, nil
}

func setPhase(p *probe.Phases, total *float64, phase string, v float64) {
	switch phase {
	case ProbePhaseDNS:
		p.DNS = v
	case ProbePhaseConnect:
		p.Connect = v
	case ProbePhaseTLS:
		p.TLS = v
	case ProbePhaseTTFB:
		p.TTFB = v
	case ProbePhaseTotal:
		*total = v
	}
}

func unixText(sec float64) string {
	return time.Unix(int64(sec), 0).UTC().Format(time.RFC3339)
}

func buildProbeBucketCountQuery(where string, bucketSec int64) string {
	return fmt.Sprintf(`
		SELECT Attributes['%[1]s'] AS host,
		       toStartOfInterval(TimeUnix, INTERVAL %[2]d SECOND) AS t,
		       count() AS n,
		       countIf(Attributes['%[3]s'] = '2xx') AS c2,
		       countIf(Attributes['%[3]s'] = '3xx') AS c3,
		       countIf(Attributes['%[3]s'] = '4xx') AS c4,
		       countIf(Attributes['%[3]s'] = '5xx') AS c5,
		       countIf(Attributes['%[4]s'] != '') AS errs
		FROM otel_metrics_gauge
		WHERE %[5]s
		GROUP BY host, t
		ORDER BY host, t
		LIMIT %[6]d`,
		ProbeAttrHost, bucketSec, ProbeAttrStatusClass, ProbeAttrErrorType, where, probeRowLimit)
}

func buildProbeBucketPhaseQuery(where string, bucketSec int64) string {
	return fmt.Sprintf(`
		SELECT Attributes['%s'] AS host,
		       toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS t,
		       Attributes['%s'] AS phase,
		       avg(Value) AS v
		FROM otel_metrics_gauge
		WHERE %s
		GROUP BY host, t, phase
		LIMIT %d`,
		ProbeAttrHost, bucketSec, ProbeAttrPhase, where, probeRowLimit)
}

// Buckets 见 ProbeQueryRepository
func (r *probeRepository) Buckets(ctx context.Context, clusterID, host string, rng repository.ProbeRange, bucket time.Duration, withPhases bool) ([]probe.HostBuckets, error) {
	skips := newScanSkips("probeBuckets")
	defer skips.report()
	bucketSec := int64(bucket / time.Second)
	if bucketSec <= 0 {
		return nil, fmt.Errorf("bucket 须为正")
	}
	hostFilter := func(where string, args []any) (string, []any) {
		if host == "" {
			return where, args
		}
		return where + fmt.Sprintf(" AND Attributes['%s'] = ?", ProbeAttrHost), append(args, host)
	}

	type key struct {
		host string
		at   time.Time
	}
	cells := map[key]*probe.Bucket{}
	var order []key
	where, args := hostFilter(probeRangeWhere(ProbeMetricStatus, clusterID, rng))
	rows, err := r.client.Query(ctx, buildProbeBucketCountQuery(where, bucketSec), args...)
	if err != nil {
		return nil, fmt.Errorf("query probe buckets: %w", err)
	}
	for rows.Next() {
		var h string
		var at time.Time
		var b probe.Bucket
		if err := rows.Scan(&h, &at, &b.Count, &b.Class2, &b.Class3, &b.Class4, &b.Class5, &b.Errors); err != nil {
			skips.add(err)
			continue
		}
		b.At = at.UTC().Format(time.RFC3339)
		k := key{h, at}
		cells[k] = &b
		order = append(order, k)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read probe buckets: %w", err)
	}

	if withPhases {
		where, args = hostFilter(probeRangeWhere(ProbeMetricDuration, clusterID, rng))
		rows, err = r.client.Query(ctx, buildProbeBucketPhaseQuery(where, bucketSec), args...)
		if err != nil {
			return nil, fmt.Errorf("query probe bucket phases: %w", err)
		}
		for rows.Next() {
			var h, phase string
			var at time.Time
			var v float64
			if err := rows.Scan(&h, &at, &phase, &v); err != nil {
				skips.add(err)
				continue
			}
			if b := cells[key{h, at}]; b != nil {
				setPhase(&b.Phases, &b.TotalMs, phase, v)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return nil, fmt.Errorf("read probe bucket phases: %w", err)
		}
	}
	// 行已按域名、时间排好：相邻的同一个域名归一组
	out := []probe.HostBuckets{}
	for _, k := range order {
		if len(out) == 0 || out[len(out)-1].Host != k.host {
			out = append(out, probe.HostBuckets{Host: k.host, Buckets: []probe.Bucket{}})
		}
		last := &out[len(out)-1]
		last.Buckets = append(last.Buckets, *cells[k])
	}
	return out, nil
}

// probeLastFailureWhere 一个域名在这段时间里没打开的：状态码类别不在打得开的类别里（没收到回应的类别为空，也算）
func probeLastFailureWhere(clusterID, host string, rng repository.ProbeRange, expect string) (string, []any) {
	where, args := probeRangeWhere(ProbeMetricStatus, clusterID, rng)
	where += fmt.Sprintf(" AND Attributes['%s'] = ?", ProbeAttrHost)
	args = append(args, host)
	good := probe.SucceededClasses(expect)
	where += fmt.Sprintf(" AND Attributes['%s'] NOT IN (%s)", ProbeAttrStatusClass, strings.TrimSuffix(strings.Repeat("?, ", len(good)), ", "))
	for _, c := range good {
		args = append(args, c)
	}
	return where, args
}

func buildProbeLastFailureQuery(where string) string {
	return fmt.Sprintf(`
		SELECT TimeUnix, Attributes['%[1]s'], Attributes['%[2]s'], Attributes['%[3]s'],
		       Attributes['%[4]s'], Attributes['%[5]s'], mapContains(Attributes, '%[5]s')
		FROM otel_metrics_gauge
		WHERE %[6]s
		ORDER BY TimeUnix DESC
		LIMIT 1`,
		ProbeAttrPath, ProbeAttrStatusCode, ProbeAttrErrorType, ProbeAttrServer, ProbeAttrContentType, where)
}

// LastFailure 见 ProbeQueryRepository
func (r *probeRepository) LastFailure(ctx context.Context, clusterID, host string, rng repository.ProbeRange, expect string) ([]probe.Attempt, error) {
	skips := newScanSkips("probeLastFailure")
	defer skips.report()
	where, args := probeLastFailureWhere(clusterID, host, rng, expect)
	rows, err := r.client.Query(ctx, buildProbeLastFailureQuery(where), args...)
	if err != nil {
		return nil, fmt.Errorf("query probe last failure: %w", err)
	}
	defer rows.Close()
	out := []probe.Attempt{}
	for rows.Next() {
		var path, code, errType, server, contentType string
		var at time.Time
		var headersKnown bool
		if err := rows.Scan(&at, &path, &code, &errType, &server, &contentType, &headersKnown); err != nil {
			skips.add(err)
			continue
		}
		status, _ := strconv.Atoi(code) // 没收到回应时为空串 → 0
		out = append(out, probe.Attempt{At: at.UTC().Format(time.RFC3339), Path: path, StatusCode: status, ErrorType: errType,
			Server: server, ContentType: contentType, HeadersKnown: headersKnown})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read probe last failure: %w", err)
	}
	return out, nil
}

// buildProbeResponsesQuery 收到回应的探测按域名、状态码类别计数（不分集群）
func buildProbeResponsesQuery(where string) string {
	return fmt.Sprintf(`
		SELECT Attributes['%[1]s'] AS host,
		       countIf(Attributes['%[2]s'] = '2xx') AS c2,
		       countIf(Attributes['%[2]s'] = '3xx') AS c3,
		       countIf(Attributes['%[2]s'] = '4xx') AS c4,
		       countIf(Attributes['%[2]s'] = '5xx') AS c5
		FROM otel_metrics_gauge
		WHERE %[3]s AND Attributes['%[4]s'] = ''
		GROUP BY host
		LIMIT %[5]d`,
		ProbeAttrHost, ProbeAttrStatusClass, where, ProbeAttrErrorType, probeRowLimit)
}

// CountResponses 见 ProbeCounter
func (r *probeRepository) CountResponses(ctx context.Context, since time.Duration, previous bool) (map[string]repository.ProbeResponses, error) {
	skips := newScanSkips("probeResponses")
	defer skips.report()
	window := since
	if previous {
		window = 2 * since
	}
	where, args := probeWhere(ProbeMetricStatus, "", window)
	if previous {
		where += fmt.Sprintf(" AND TimeUnix < now() - INTERVAL %d SECOND", sinceSeconds(since))
	}
	rows, err := r.client.Query(ctx, buildProbeResponsesQuery(where), args...)
	if err != nil {
		return nil, fmt.Errorf("query probe responses: %w", err)
	}
	defer rows.Close()
	out := map[string]repository.ProbeResponses{}
	for rows.Next() {
		var host string
		var c repository.ProbeResponses
		if err := rows.Scan(&host, &c.Class2, &c.Class3, &c.Class4, &c.Class5); err != nil {
			skips.add(err)
			continue
		}
		out[host] = c
	}
	return out, rows.Err()
}

// probeSlotExpr 分段的时间列：bucket = 0 时整段是一格（零值时刻）
func probeSlotExpr(bucket time.Duration) string {
	if bucket <= 0 {
		return "toDateTime(0)"
	}
	return fmt.Sprintf("toStartOfInterval(TimeUnix, INTERVAL %d SECOND)", sinceSeconds(bucket))
}

// ResponsesBySlot 见 ProbeCounter
func (r *probeRepository) ResponsesBySlot(ctx context.Context, since, bucket time.Duration) (map[repository.ProbeSlot]repository.ProbeResponses, error) {
	skips := newScanSkips("probeResponsesBySlot")
	defer skips.report()
	where, args := probeWhere(ProbeMetricStatus, "", since)
	q := fmt.Sprintf(`
		SELECT Attributes['%[1]s'] AS host, %[6]s AS slot,
		       countIf(Attributes['%[2]s'] = '2xx'), countIf(Attributes['%[2]s'] = '3xx'),
		       countIf(Attributes['%[2]s'] = '4xx'), countIf(Attributes['%[2]s'] = '5xx')
		FROM otel_metrics_gauge
		WHERE %[3]s AND Attributes['%[4]s'] = ''
		GROUP BY host, slot
		LIMIT %[5]d`,
		ProbeAttrHost, ProbeAttrStatusClass, where, ProbeAttrErrorType, probeRowLimit, probeSlotExpr(bucket))
	rows, err := r.client.Query(ctx, q, args...)
	if err != nil {
		return nil, fmt.Errorf("query probe responses by slot: %w", err)
	}
	defer rows.Close()
	out := map[repository.ProbeSlot]repository.ProbeResponses{}
	for rows.Next() {
		var slot repository.ProbeSlot
		var c repository.ProbeResponses
		if err := rows.Scan(&slot.Host, &slot.At, &c.Class2, &c.Class3, &c.Class4, &c.Class5); err != nil {
			skips.add(err)
			continue
		}
		if bucket <= 0 {
			slot.At = time.Time{}
		}
		out[slot] = c
	}
	return out, rows.Err()
}

// buildProbeDurationsQuery 每个域名（每段）总耗时落在各边界以内的次数、总次数与耗时之和；边界作为参数
func buildProbeDurationsQuery(where string, bounds int, bucket time.Duration) string {
	cols := make([]string, bounds)
	for i := range cols {
		cols[i] = "countIf(Value <= ?)"
	}
	return fmt.Sprintf(`
		SELECT Attributes['%[1]s'] AS host, %[2]s AS slot, %[3]s, count(), sum(Value)
		FROM otel_metrics_gauge
		WHERE %[4]s AND Attributes['%[5]s'] = '%[6]s'
		GROUP BY host, slot
		LIMIT %[7]d`,
		ProbeAttrHost, probeSlotExpr(bucket), strings.Join(cols, ", "), where, ProbeAttrPhase, ProbePhaseTotal, probeRowLimit)
}

// Durations 见 ProbeCounter。耗时指标不带结果，没收到回应的那几次也在里面；扣的时候按桶夹到 0
func (r *probeRepository) Durations(ctx context.Context, since time.Duration, previous bool, bounds []float64, bucket time.Duration) (map[repository.ProbeSlot]repository.ProbeDurations, error) {
	if len(bounds) == 0 {
		return map[repository.ProbeSlot]repository.ProbeDurations{}, nil
	}
	skips := newScanSkips("probeDurations")
	defer skips.report()
	window := since
	if previous && bucket <= 0 {
		window = 2 * since
	}
	where, whereArgs := probeWhere(ProbeMetricDuration, "", window)
	if previous && bucket <= 0 {
		where += fmt.Sprintf(" AND TimeUnix < now() - INTERVAL %d SECOND", sinceSeconds(since))
	}
	// 参数顺序与 SQL 里 ? 出现的顺序一致：先是 SELECT 里的各边界，再是 WHERE
	args := make([]any, 0, len(bounds)+len(whereArgs))
	for _, b := range bounds {
		args = append(args, b)
	}
	args = append(args, whereArgs...)
	rows, err := r.client.Query(ctx, buildProbeDurationsQuery(where, len(bounds), bucket), args...)
	if err != nil {
		return nil, fmt.Errorf("query probe durations: %w", err)
	}
	defer rows.Close()
	out := map[repository.ProbeSlot]repository.ProbeDurations{}
	for rows.Next() {
		var slot repository.ProbeSlot
		cum := make([]uint64, len(bounds))
		var total uint64
		var sum float64
		dest := []any{&slot.Host, &slot.At}
		for i := range cum {
			dest = append(dest, &cum[i])
		}
		dest = append(dest, &total, &sum)
		if err := rows.Scan(dest...); err != nil {
			skips.add(err)
			continue
		}
		if bucket <= 0 {
			slot.At = time.Time{}
		}
		out[slot] = repository.ProbeDurations{Buckets: perBucket(cum, total), Sum: sum}
	}
	return out, rows.Err()
}

// perBucket 「边界以内的次数」（累计）→ 每桶的次数，最后一格是超出最后边界的
func perBucket(cum []uint64, total uint64) []int64 {
	out := make([]int64, len(cum)+1)
	var prev uint64
	for i, c := range cum {
		if c >= prev {
			out[i] = int64(c - prev)
		}
		prev = c
	}
	if total >= prev {
		out[len(cum)] = int64(total - prev)
	}
	return out
}

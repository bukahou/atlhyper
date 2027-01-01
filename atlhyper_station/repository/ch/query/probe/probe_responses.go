// probe_responses.go 外部探测的最近一次失败，与各类响应的次数。

package probe

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/common/metricnames"
	"AtlHyper/model/probe"
)

// probeLastFailureWhere 一个域名在这段时间里没打开的：状态码类别不在打得开的类别里（没收到回应的类别为空，也算）
func probeLastFailureWhere(clusterID, host string, rng repository.ProbeRange, expect string) (string, []any) {
	where, args := probeRangeWhere(metricnames.ProbeMetricStatus, clusterID, rng)
	where += fmt.Sprintf(" AND Attributes['%s'] = ?", metricnames.ProbeAttrHost)
	args = append(args, host)
	good := probe.SucceededClasses(expect)
	where += fmt.Sprintf(" AND Attributes['%s'] NOT IN (%s)", metricnames.ProbeAttrStatusClass, strings.TrimSuffix(strings.Repeat("?, ", len(good)), ", "))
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
		metricnames.ProbeAttrPath, metricnames.ProbeAttrStatusCode, metricnames.ProbeAttrErrorType, metricnames.ProbeAttrServer, metricnames.ProbeAttrContentType, where)
}

// LastFailure 见 ProbeQueryRepository
func (r *probeRepository) LastFailure(ctx context.Context, clusterID, host string, rng repository.ProbeRange, expect string) ([]probe.Attempt, error) {
	skips := sqlpart.NewScanSkips("probeLastFailure")
	defer skips.Report()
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
			skips.Add(err)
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

func buildProbeFirstOpenedQuery(where string, classes int) string {
	return fmt.Sprintf(`
		SELECT Attributes['%[1]s'] AS host, min(TimeUnix) AS opened_at
		FROM otel_metrics_gauge
		WHERE %[2]s AND Attributes['%[3]s'] IN (%[4]s)
		GROUP BY host
		LIMIT %[5]d`,
		metricnames.ProbeAttrHost, where, metricnames.ProbeAttrStatusClass, strings.TrimSuffix(strings.Repeat("?, ", classes), ", "), probeRowLimit)
}

// FirstOpened 见 ProbeQueryRepository
func (r *probeRepository) FirstOpened(ctx context.Context, clusterID string, rng repository.ProbeRange) ([]probe.FirstOpened, error) {
	skips := sqlpart.NewScanSkips("probeFirstOpened")
	defer skips.Report()
	where, args := probeRangeWhere(metricnames.ProbeMetricStatus, clusterID, rng)
	classes := probe.SucceededClasses(probe.Expect2xx3xx)
	for _, c := range classes {
		args = append(args, c)
	}
	rows, err := r.client.Query(ctx, buildProbeFirstOpenedQuery(where, len(classes)), args...)
	if err != nil {
		return nil, fmt.Errorf("query probe first opened: %w", err)
	}
	defer rows.Close()
	out := []probe.FirstOpened{}
	for rows.Next() {
		var host string
		var at time.Time
		if err := rows.Scan(&host, &at); err != nil {
			skips.Add(err)
			continue
		}
		out = append(out, probe.FirstOpened{Host: host, At: at.UTC().Format(time.RFC3339)})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read probe first opened: %w", err)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Host < out[j].Host })
	return out, nil
}

func buildProbeOpenedOverHTTPSQuery(where string) string {
	return fmt.Sprintf(`
		SELECT DISTINCT Attributes['%[1]s'] AS host
		FROM otel_metrics_gauge
		WHERE %[2]s AND Attributes['%[3]s'] = '' AND Attributes['%[4]s'] != '%[5]s'
		LIMIT %[6]d`,
		metricnames.ProbeAttrHost, where, metricnames.ProbeAttrErrorType, metricnames.ProbeAttrScheme, probe.SchemeHTTP, probeRowLimit)
}

// OpenedOverHTTPS 见 ProbeQueryRepository
func (r *probeRepository) OpenedOverHTTPS(ctx context.Context, clusterID string, since time.Duration) ([]string, error) {
	where, args := probeWhere(metricnames.ProbeMetricStatus, clusterID, since)
	rows, err := r.client.Query(ctx, buildProbeOpenedOverHTTPSQuery(where), args...)
	if err != nil {
		return nil, fmt.Errorf("query hosts opened over https: %w", err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var host string
		if err := rows.Scan(&host); err != nil {
			return nil, fmt.Errorf("scan host opened over https: %w", err) // 少一个就会把有 TLS 的入口当成没有
		}
		out = append(out, host)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read hosts opened over https: %w", err)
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
		metricnames.ProbeAttrHost, metricnames.ProbeAttrStatusClass, where, metricnames.ProbeAttrErrorType, probeRowLimit)
}

// CountResponses 见 ProbeCounter
func (r *probeRepository) CountResponses(ctx context.Context, since time.Duration, previous bool) (map[string]repository.ProbeResponses, error) {
	skips := sqlpart.NewScanSkips("probeResponses")
	defer skips.Report()
	window := since
	if previous {
		window = 2 * since
	}
	where, args := probeWhere(metricnames.ProbeMetricStatus, "", window)
	if previous {
		where += fmt.Sprintf(" AND TimeUnix < now() - INTERVAL %d SECOND", sqlpart.SinceSeconds(since))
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
			skips.Add(err)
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
	return fmt.Sprintf("toStartOfInterval(TimeUnix, INTERVAL %d SECOND)", sqlpart.SinceSeconds(bucket))
}

// ResponsesBySlot 见 ProbeCounter
func (r *probeRepository) ResponsesBySlot(ctx context.Context, since, bucket time.Duration) (map[repository.ProbeSlot]repository.ProbeResponses, error) {
	return r.ResponsesInRange(ctx, repository.ProbeRange{Since: since}, bucket)
}

// ResponsesInRange 见 ProbeSlotCounter
func (r *probeRepository) ResponsesInRange(ctx context.Context, rng repository.ProbeRange, bucket time.Duration) (map[repository.ProbeSlot]repository.ProbeResponses, error) {
	skips := sqlpart.NewScanSkips("probeResponsesBySlot")
	defer skips.Report()
	where, args := probeRangeWhere(metricnames.ProbeMetricStatus, "", rng)
	q := fmt.Sprintf(`
		SELECT Attributes['%[1]s'] AS host, %[6]s AS slot,
		       countIf(Attributes['%[2]s'] = '2xx'), countIf(Attributes['%[2]s'] = '3xx'),
		       countIf(Attributes['%[2]s'] = '4xx'), countIf(Attributes['%[2]s'] = '5xx')
		FROM otel_metrics_gauge
		WHERE %[3]s AND Attributes['%[4]s'] = ''
		GROUP BY host, slot
		LIMIT %[5]d`,
		metricnames.ProbeAttrHost, metricnames.ProbeAttrStatusClass, where, metricnames.ProbeAttrErrorType, probeRowLimit, probeSlotExpr(bucket))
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
			skips.Add(err)
			continue
		}
		if bucket <= 0 {
			slot.At = time.Time{}
		}
		out[slot] = c
	}
	return out, rows.Err()
}

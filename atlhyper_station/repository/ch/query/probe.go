package query

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/common/metricnames"
	"AtlHyper/model/probe"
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
	where := fmt.Sprintf("ServiceName = ? AND MetricName = ? AND TimeUnix >= now() - INTERVAL %d SECOND", sqlpart.SinceSeconds(since))
	args := []any{metricnames.ProbeServiceName, metric}
	if clusterID != "" {
		where += " AND " + sqlpart.ResourceAttrExpr("", metricnames.ProbeResourceCluster) + " = ?"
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
	args := []any{metricnames.ProbeServiceName, metric, rng.From.UTC(), rng.To.UTC()}
	if clusterID != "" {
		where += " AND " + sqlpart.ResourceAttrExpr("", metricnames.ProbeResourceCluster) + " = ?"
		args = append(args, clusterID)
	}
	return where, args
}

func buildProbeAttemptsQuery(where string, attempts int) string {
	return fmt.Sprintf(`
		SELECT Attributes['%[1]s'] AS host, TimeUnix, Attributes['%[2]s'], Attributes['%[3]s'], Attributes['%[4]s'],
		       Attributes['%[5]s'], Attributes['%[6]s'], mapContains(Attributes, '%[6]s'), Attributes['%[10]s']
		FROM otel_metrics_gauge
		WHERE %[7]s
		ORDER BY host, TimeUnix DESC
		LIMIT %[8]d BY host
		LIMIT %[9]d`,
		metricnames.ProbeAttrHost, metricnames.ProbeAttrPath, metricnames.ProbeAttrStatusCode, metricnames.ProbeAttrErrorType, metricnames.ProbeAttrServer, metricnames.ProbeAttrContentType, where, attempts, probeRowLimit, metricnames.ProbeAttrScheme)
}

func buildProbePhasesQuery(where string) string {
	return fmt.Sprintf(`
		SELECT Attributes['%s'] AS host, Attributes['%s'] AS phase, max(TimeUnix) AS last_ts, argMax(Value, TimeUnix) AS v
		FROM otel_metrics_gauge
		WHERE %s
		GROUP BY host, phase
		LIMIT %d`,
		metricnames.ProbeAttrHost, metricnames.ProbeAttrPhase, where, probeRowLimit)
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
		metricnames.ProbeAttrCertTarget, where, probeRowLimit)
}

// Latest 见 ProbeQueryRepository
func (r *probeRepository) Latest(ctx context.Context, clusterID string, since time.Duration, attempts int) ([]probe.HostLatest, error) {
	if attempts <= 0 {
		attempts = 1
	}
	skips := sqlpart.NewScanSkips("probeLatest")
	defer skips.Report()

	byHost := map[string]*probe.HostLatest{}
	latestAt := map[string]time.Time{}
	where, args := probeWhere(metricnames.ProbeMetricStatus, clusterID, since)
	rows, err := r.client.Query(ctx, buildProbeAttemptsQuery(where, attempts), args...)
	if err != nil {
		return nil, fmt.Errorf("query probe attempts: %w", err)
	}
	for rows.Next() {
		var host, path, code, errType, server, contentType, scheme string
		var at time.Time
		var headersKnown bool
		if err := rows.Scan(&host, &at, &path, &code, &errType, &server, &contentType, &headersKnown, &scheme); err != nil {
			skips.Add(err)
			continue
		}
		h := byHost[host]
		if h == nil {
			h = &probe.HostLatest{Host: host, Attempts: []probe.Attempt{}}
			byHost[host] = h
			latestAt[host] = at
		}
		status, _ := strconv.Atoi(code) // 没收到回应时为空串 → 0
		h.Attempts = append(h.Attempts, probe.Attempt{At: at.UTC().Format(time.RFC3339), Path: path, StatusCode: status, ErrorType: errType, Scheme: scheme,
			Server: server, ContentType: contentType, HeadersKnown: headersKnown})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read probe attempts: %w", err)
	}

	// 最近一次的各段耗时：只取与最近一次结果同一轮的点（失败的那次没走到的段不拿更早一次的值来凑）
	where, args = probeWhere(metricnames.ProbeMetricDuration, clusterID, since)
	rows, err = r.client.Query(ctx, buildProbePhasesQuery(where), args...)
	if err != nil {
		return nil, fmt.Errorf("query probe phases: %w", err)
	}
	for rows.Next() {
		var host, phase string
		var at time.Time
		var v float64
		if err := rows.Scan(&host, &phase, &at, &v); err != nil {
			skips.Add(err)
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

	where, args = probeWhere(metricnames.ProbeMetricCertLeft, clusterID, probeCertLookback)
	rows, err = r.client.Query(ctx, buildProbeCertQuery(where), args...)
	if err != nil {
		return nil, fmt.Errorf("query probe certs: %w", err)
	}
	for rows.Next() {
		var host string
		var notAfter, minNotAfter float64
		if err := rows.Scan(&host, &notAfter, &minNotAfter); err != nil {
			skips.Add(err)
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
	case metricnames.ProbePhaseDNS:
		p.DNS = v
	case metricnames.ProbePhaseConnect:
		p.Connect = v
	case metricnames.ProbePhaseTLS:
		p.TLS = v
	case metricnames.ProbePhaseTTFB:
		p.TTFB = v
	case metricnames.ProbePhaseTotal:
		*total = v
	}
}

func unixText(sec float64) string {
	return time.Unix(int64(sec), 0).UTC().Format(time.RFC3339)
}

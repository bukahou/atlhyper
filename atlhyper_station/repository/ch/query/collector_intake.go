// collector_intake.go 最近一天里有多少数据没收下、没写进库，现在等着写的排了多长。指标的名字见 common/metricnames。
package query

import (
	"context"
	"fmt"
	"math"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_station/repository"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/common/metricnames"
	"AtlHyper/model/cluster"
)

const (
	intakeWindow = 24 * time.Hour
	// intakeTTL 查一次用多久：采集器一分钟才抓一次自己
	intakeTTL = time.Minute
	// intakeStartSlack 一条序列的第一个点离窗口的开头这么远以上，才算是这一天里才出现的（几次抓取的间隔）
	intakeStartSlack = 3 * time.Minute
	// intakeQueueWindow 队列的读数只看最近几分钟的
	intakeQueueWindow = 5 * time.Minute
	// maxIntakeSeries 一次最多读多少条序列（信号 × 接收或导出的部件，正常十几条）
	maxIntakeSeries = 200
)

type collectorIntakeRepository struct {
	client sdk.ClickHouseClient
	now    func() time.Time

	mu       sync.Mutex
	queried  bool
	latest   *cluster.TelemetryIntake
	latestAt time.Time
}

// NewCollectorIntakeRepository 创建采集器收与写的情况的查询仓库
func NewCollectorIntakeRepository(client sdk.ClickHouseClient) repository.TelemetryIntakeRepository {
	return &collectorIntakeRepository{client: client, now: time.Now}
}

// RecentTelemetryIntake 见 repository.TelemetryIntakeRepository
func (r *collectorIntakeRepository) RecentTelemetryIntake(ctx context.Context) (*cluster.TelemetryIntake, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := r.now()
	if r.queried && now.Sub(r.latestAt) < intakeTTL {
		return r.latest, nil
	}
	intake, err := r.query(ctx, now)
	if err != nil {
		return nil, err
	}
	r.queried, r.latest, r.latestAt = true, intake, now
	return intake, nil
}

// intakeCountersQuery 各条累计值这一天里的每个点。只在真的丢过之后才有这些序列，平时一行都没有
func intakeCountersQuery() string {
	names := metricnames.CollectorIntakeMetrics()
	counters := names[:len(names)-2] // 后两个是队列的
	return fmt.Sprintf(`
		SELECT metric, arrayMap(x -> x.1, points) AS at, arrayMap(x -> x.2, points) AS value
		FROM (
			SELECT MetricName AS metric, %s AS series, arraySort(groupArray((toInt64(toUnixTimestamp(TimeUnix)), Value))) AS points
			FROM otel_metrics_sum
			WHERE ServiceName = '' AND MetricName IN ('%s') AND TimeUnix >= now() - INTERVAL %d SECOND
			GROUP BY metric, series
		)
		LIMIT %d`, sqlpart.RuntimeSeriesKey, strings.Join(counters, "', '"), int64(intakeWindow/time.Second), maxIntakeSeries)
}

func intakeQueuesQuery() string {
	return fmt.Sprintf(`
		SELECT Attributes['exporter'] AS exporter, Attributes['data_type'] AS signal,
		       argMaxIf(Value, TimeUnix, MetricName = '%[1]s') AS queued, argMaxIf(Value, TimeUnix, MetricName = '%[2]s') AS capacity, max(TimeUnix) AS at
		FROM otel_metrics_gauge
		WHERE ServiceName = '' AND MetricName IN ('%[1]s', '%[2]s') AND TimeUnix >= now() - INTERVAL %[3]d SECOND
		GROUP BY exporter, signal
		LIMIT %[4]d`, metricnames.CollectorQueueSize, metricnames.CollectorQueueCapacity, int64(intakeQueueWindow/time.Second), maxIntakeSeries)
}

// query 两样都没有时是 nil：采集器没有抓自己
func (r *collectorIntakeRepository) query(ctx context.Context, now time.Time) (*cluster.TelemetryIntake, error) {
	out := &cluster.TelemetryIntake{Lost: []cluster.IntakeLoss{}, Refused: []cluster.IntakeLoss{}}
	counters, err := r.addCounters(ctx, out, now.Add(-intakeWindow))
	if err != nil {
		return nil, fmt.Errorf("查没收下、没写进库的数据: %w", err)
	}
	queues, err := r.addQueues(ctx, out)
	if err != nil {
		return nil, fmt.Errorf("查等着写进库的队列: %w", err)
	}
	if counters+queues == 0 {
		return nil, nil
	}
	return out, nil
}

func (r *collectorIntakeRepository) addCounters(ctx context.Context, out *cluster.TelemetryIntake, since time.Time) (series int, err error) {
	rows, err := r.client.Query(ctx, intakeCountersQuery())
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var metric string
		var at []int64
		var value []float64
		if err := rows.Scan(&metric, &at, &value); err != nil {
			return series, err
		}
		series++
		loss := grownSince(at, value, since)
		for _, s := range metricnames.IntakeSignalSuffixes {
			loss.Signal = s.Signal
			switch metric {
			case metricnames.CollectorLostPrefix + s.Suffix:
				out.Lost = addLoss(out.Lost, loss)
			case metricnames.CollectorRefusedPrefix + s.Suffix:
				out.Refused = addLoss(out.Refused, loss)
			}
		}
	}
	return series, rows.Err()
}

// grownSince 一条累计值从 since 起涨了多少、第一次与最后一次是什么时候涨的。
// 比前一个小是采集器重启过，从 0 重新数；第一个点离 since 很远的是这段时间里才出现的，那之前是 0
func grownSince(at []int64, value []float64, since time.Time) (loss cluster.IntakeLoss) {
	previous := 0.0
	for i, v := range value {
		when := time.Unix(at[i], 0).UTC()
		if i == 0 && when.Sub(since) < intakeStartSlack {
			previous = v
			continue
		}
		grown := v - previous
		if grown < 0 {
			grown = v
		}
		previous = v
		if grown <= 0 {
			continue
		}
		if loss.Items += int64(grown); loss.FirstAt.IsZero() {
			loss.FirstAt = when
		}
		loss.LastAt = when
	}
	return loss
}

// addLoss 同一种信号的几条序列（几个接收的部件、采集器重启前后）相加
func addLoss(list []cluster.IntakeLoss, one cluster.IntakeLoss) []cluster.IntakeLoss {
	if one.Items == 0 {
		return list
	}
	for i := range list {
		have := &list[i]
		if have.Signal != one.Signal {
			continue
		}
		have.Items += one.Items
		if one.FirstAt.Before(have.FirstAt) {
			have.FirstAt = one.FirstAt
		}
		if one.LastAt.After(have.LastAt) {
			have.LastAt = one.LastAt
		}
		return list
	}
	return append(list, one)
}

func (r *collectorIntakeRepository) addQueues(ctx context.Context, out *cluster.TelemetryIntake) (queues int, err error) {
	rows, err := r.client.Query(ctx, intakeQueuesQuery())
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	for rows.Next() {
		var exporter, signal string
		var queued, capacity float64
		var at time.Time
		if err := rows.Scan(&exporter, &signal, &queued, &capacity, &at); err != nil {
			return queues, err
		}
		queues++
		if capacity <= 0 {
			continue
		}
		out.QueuePct = max(out.QueuePct, math.Round(queued/capacity*1000)/10)
		if at.After(out.QueueAt) {
			out.QueueAt = at.UTC()
		}
	}
	return queues, rows.Err()
}

// metrics_disk_flush.go 各盘刷写（把盘自己缓存里的数据真正落盘）平均要多久。

package query

import (
	"context"
	"fmt"
	"sync"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/common/logger"
	"AtlHyper/model/metrics"
)

// 刷写的两项是累计值：平均 = 耗时的增量 ÷ 次数的增量。不是哪里都有（optionalMetrics），没有时不带这个数，主控改看写入平均。
// 所有节点共用一条查询，结果留 diskFlushTTL。

const (
	metricDiskFlushes      = "node_disk_flush_requests_total"
	metricDiskFlushSeconds = "node_disk_flush_requests_time_seconds_total"
	// diskFlushWindow 平均多长一段：到最后一次采样为止的一分钟（采样到查得到之间隔着攒批，按现在往前数会缺一截）
	diskFlushWindow = time.Minute
	// diskFlushLookback 读多长一段来找这一分钟；diskFlushStale 最后一次采样早于这么久就不算新读数
	diskFlushLookback = 3 * time.Minute
	diskFlushStale    = 2 * time.Minute
	// diskFlushTTL 查一次用多久：一轮里的各节点共用，下一轮（30 秒）再查；失败也过这么久才再试
	diskFlushTTL = 10 * time.Second
	// maxDiskFlushRows 每块盘两行（分区也各算一块），远多于正常集群
	maxDiskFlushRows = 20000
)

// diskFlushes 各节点各盘的刷写（host → 整盘的设备名），由 metricsRepository 持有，所有节点共用
type diskFlushes struct {
	mu        sync.Mutex
	checkedAt time.Time
	byHost    map[string]map[string]metrics.DiskFlush
}

// diskFlushQuery 各盘最近一分钟刷了几次、一共花了多久、这一段实际多长。
// 采样时刻有零点几秒的出入，多放一秒，免得把正好一分钟前的那次漏掉
func diskFlushQuery() string {
	return fmt.Sprintf(`
		SELECT host, device, MetricName, %s AS delta,
		       toInt64(toUnixTimestamp(max(TimeUnix))) - toInt64(toUnixTimestamp(min(TimeUnix))) AS seconds
		FROM (
			SELECT host, device, MetricName, TimeUnix, Value,
			       max(TimeUnix) OVER (PARTITION BY host, device, MetricName) AS last_at
			FROM (
				SELECT ResourceAttributes['net.host.name'] AS host, Attributes['device'] AS device, MetricName, TimeUnix, Value
				FROM otel_metrics_sum
				WHERE MetricName IN ('%s', '%s')
				  AND TimeUnix >= now() - INTERVAL %d SECOND
			)
		)
		WHERE TimeUnix >= last_at - INTERVAL %d SECOND
		GROUP BY host, device, MetricName
		HAVING `+sqlpart.TwoSamples+` AND max(TimeUnix) >= now() - INTERVAL %d SECOND
		LIMIT %d`, sqlpart.GaugeCounterDelta, metricDiskFlushes, metricDiskFlushSeconds,
		int64(diskFlushLookback/time.Second), int64(diskFlushWindow/time.Second)+1, int64(diskFlushStale/time.Second), maxDiskFlushRows)
}

// diskFlushOf 一台节点各盘的刷写；没有数据、这一次没查到时为空
func (r *metricsRepository) diskFlushOf(ctx context.Context, host string) map[string]metrics.DiskFlush {
	r.flushes.mu.Lock()
	defer r.flushes.mu.Unlock()
	if now := time.Now(); r.flushes.checkedAt.IsZero() || now.Sub(r.flushes.checkedAt) >= diskFlushTTL {
		r.flushes.checkedAt = now
		var err error
		if r.flushes.byHost, err = r.queryDiskFlushes(ctx); err != nil {
			logger.Warn("磁盘刷写耗时查询失败，这一轮不带", "err", err)
		}
	}
	return r.flushes.byHost[host]
}

func (r *metricsRepository) queryDiskFlushes(ctx context.Context) (map[string]map[string]metrics.DiskFlush, error) {
	rows, err := r.client.Query(ctx, diskFlushQuery())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type disk struct{ host, device string }
	type counted struct {
		flushes, spent       float64
		seconds              int64
		hasFlushes, hasSpent bool
	}
	disks := map[disk]*counted{}
	for rows.Next() {
		var key disk
		var name string
		var delta float64
		var seconds int64
		if err := rows.Scan(&key.host, &key.device, &name, &delta, &seconds); err != nil {
			return nil, err
		}
		if !isWholeBlockDevice(key.device) {
			continue
		}
		c := disks[key]
		if c == nil {
			c = &counted{}
			disks[key] = c
		}
		switch name {
		case metricDiskFlushes:
			c.flushes, c.seconds, c.hasFlushes = delta, seconds, true
		case metricDiskFlushSeconds:
			c.spent, c.hasSpent = delta, true
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	out := map[string]map[string]metrics.DiskFlush{}
	for key, c := range disks {
		if !c.hasFlushes || !c.hasSpent || c.seconds <= 0 {
			continue
		}
		if out[key.host] == nil {
			out[key.host] = map[string]metrics.DiskFlush{}
		}
		out[key.host][key.device] = metrics.DiskFlush{AwaitMs: awaitMs(c.spent, c.flushes), PerMinute: sqlpart.RoundTo(c.flushes*60/float64(c.seconds), 1)}
	}
	return out, nil
}

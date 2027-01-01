// packet_drops_usual.go 各节点平时丢多少包：前 7 天（不算最近一小时，出着的事不混进去）每 10 分钟一段的 95 分位，一小时算一次。

package query

import (
	"context"
	"fmt"
	"slices"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/common/metricnames"
)

const (
	usualLookback = 7 * 24 * time.Hour
	usualExcludes = time.Hour
	usualTTL      = time.Hour
	// usualRetry 算平时失败之后多久再试
	usualRetry = 10 * time.Minute
	// maxUsualDropRows 最多读多少行（节点 × 原因 × 1008 段）
	maxUsualDropRows = 200000
)

type nodeReason struct{ node, reason string }

// usualBook 各节点平时的样子
type usualBook struct {
	windows map[string]int
	drops   map[nodeReason]int64
}

func usualRange() string {
	return fmt.Sprintf("TimeUnix >= now() - INTERVAL %d SECOND AND TimeUnix < now() - INTERVAL %d SECOND", int64(usualLookback/time.Second), int64(usualExcludes/time.Second))
}

// usualWindowsQuery 平时那几天里每台抓到过几段
func usualWindowsQuery() string {
	return fmt.Sprintf(`
		SELECT Attributes['%s'] AS node, toInt64(uniqExact(intDiv(toUnixTimestamp(TimeUnix), %d))) AS windows
		FROM otel_metrics_gauge
		WHERE ServiceName = '%s' AND MetricName = 'up' AND Value = 1 AND %s
		GROUP BY node
		LIMIT %d`, metricnames.PacketDropNode, int64(dropWindow/time.Second), metricnames.PacketDropJob, usualRange(), maxDropRows)
}

// usualDropsQuery 平时那几天里有丢包的各段丢了几个（段与段之间的那一次采样不算在内，少数一成左右）
func usualDropsQuery() string {
	return fmt.Sprintf(`
		SELECT node, reason, bucket, sum(delta) AS total
		FROM (
			SELECT Attributes['%s'] AS node, Attributes['reason'] AS reason, toInt64(intDiv(toUnixTimestamp(TimeUnix), %d)) AS bucket, %s AS delta
			FROM otel_metrics_sum
			WHERE MetricName = '%s' AND %s
			GROUP BY node, reason, bucket, %s
		)
		GROUP BY node, reason, bucket
		HAVING total > 0
		LIMIT %d`, metricnames.PacketDropNode, int64(dropWindow/time.Second), sqlpart.GaugeCounterDelta, metricnames.MetricPacketDrops, usualRange(), dropSeriesKey, maxUsualDropRows)
}

func (r *packetDropRepository) queryUsual(ctx context.Context) (usualBook, error) {
	book := usualBook{windows: map[string]int{}, drops: map[nodeReason]int64{}}
	rows, err := r.client.Query(ctx, usualWindowsQuery())
	if err != nil {
		return book, err
	}
	defer rows.Close()
	for rows.Next() {
		var node string
		var n int64
		if err := rows.Scan(&node, &n); err != nil {
			return book, err
		}
		book.windows[node] = int(n)
	}
	if err := rows.Err(); err != nil {
		return book, err
	}
	buckets, err := r.client.Query(ctx, usualDropsQuery())
	if err != nil {
		return book, err
	}
	defer buckets.Close()
	totals := map[nodeReason]map[int64]float64{} // 几种写法归成同一种原因的，同一段里相加
	for buckets.Next() {
		var node, reason string
		var bucket int64
		var total float64
		if err := buckets.Scan(&node, &reason, &bucket, &total); err != nil {
			return book, err
		}
		key := nodeReason{node, dropReasonOf(reason)}
		if totals[key] == nil {
			totals[key] = map[int64]float64{}
		}
		totals[key][bucket] += total
	}
	if err := buckets.Err(); err != nil {
		return book, err
	}
	for key, perBucket := range totals {
		values := make([]float64, 0, len(perBucket))
		for _, v := range perBucket {
			values = append(values, v)
		}
		book.drops[key] = usualDrops(values, book.windows[key.node])
	}
	return book, nil
}

// usualDrops 95 分位：totals 是有丢包的各段，其余各段（共 windows 段）是 0
func usualDrops(totals []float64, windows int) int64 {
	windows = max(windows, len(totals))
	if windows == 0 {
		return 0
	}
	at := (windows*95+99)/100 - 1 - (windows - len(totals))
	if at < 0 {
		return 0
	}
	slices.Sort(totals)
	return int64(totals[at] + 0.5)
}

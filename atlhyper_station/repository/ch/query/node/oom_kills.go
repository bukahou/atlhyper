package node

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"AtlHyper/common/logger"
	"AtlHyper/model/metrics"
)

// 最近一段时间里有几个进程因为内存不够被系统终止：内核的计数（开机清零，只增不减）在这段时间里涨了多少。
//
// 所有节点共用一条查询，只扫这一个指标（每台每天 5760 行），只交回「第一行 + 每次变化一行」，结果留 oomKillsTTL。

const (
	metricOOMKills = "node_vmstat_oom_kill"
	// oomKillsWindow 看多长一段
	oomKillsWindow = 24 * time.Hour
	// oomKillsTTL 查一次用多久；查失败也过这么久才再试
	oomKillsTTL = time.Minute
	// maxOOMKillRows 一次最多读多少行（正常是每台一行，加上每次变化一行）；读到这么多就是没读全，见 errOOMKillsCut
	maxOOMKillRows = 20000
)

// errOOMKillsCut 读到了行数上限：后面的没读到，数出来的会少
var errOOMKillsCut = errors.New("变化的行数到了一次最多读的上限，没有读全")

// oomKills 各节点最近新增了几个（按主机标识），由 metricsRepository 持有，所有节点共用
type oomKills struct {
	mu        sync.Mutex
	checkedAt time.Time
	byHost    map[string]metrics.OOMKills
}

// recentOOMKills 一台节点最近 oomKillsWindow 里新增了几个；没有采样、没查到为 nil（不知道，⛔ 不当成没有）
func (r *metricsRepository) recentOOMKills(ctx context.Context, host string) *metrics.OOMKills {
	r.kills.mu.Lock()
	defer r.kills.mu.Unlock()
	if now := time.Now(); r.kills.checkedAt.IsZero() || now.Sub(r.kills.checkedAt) >= oomKillsTTL {
		r.kills.checkedAt = now
		var err error
		if r.kills.byHost, err = r.queryOOMKills(ctx); err != nil {
			logger.Warn("最近被终止的进程数查询失败，这一轮按不知道处理", "err", err)
		}
	}
	if k, ok := r.kills.byHost[host]; ok {
		return &k
	}
	return nil
}

// oomKillsQuery 各节点的第一次采样与每次变化（相邻两次的计数不同）
func oomKillsQuery(since time.Duration) string {
	return fmt.Sprintf(`
		SELECT host, ts, value, prev_ts, prev_value
		FROM (
			SELECT host, ts, value,
			       lagInFrame(ts, 1, toInt64(0)) OVER (PARTITION BY host ORDER BY ts) AS prev_ts,
			       lagInFrame(value, 1, value) OVER (PARTITION BY host ORDER BY ts) AS prev_value
			FROM (
				SELECT ResourceAttributes['net.host.name'] AS host,
				       toInt64(toUnixTimestamp(TimeUnix)) AS ts,
				       Value AS value
				FROM otel_metrics_gauge
				WHERE MetricName = '%s'
				  AND TimeUnix >= now() - INTERVAL %d SECOND
			)
		)
		WHERE prev_ts = 0 OR value != prev_value
		ORDER BY host, ts
		LIMIT %d`, metricOOMKills, int64(since/time.Second), maxOOMKillRows)
}

func (r *metricsRepository) queryOOMKills(ctx context.Context) (map[string]metrics.OOMKills, error) {
	rows, err := r.client.Query(ctx, oomKillsQuery(oomKillsWindow))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out, read := map[string]metrics.OOMKills{}, 0
	for rows.Next() {
		read++
		var host string
		var ts, prevTS int64
		var value, prev float64
		if err := rows.Scan(&host, &ts, &value, &prevTS, &prev); err != nil {
			return nil, err // 少一行数就不对
		}
		k := out[host]
		switch {
		case prevTS == 0:
			k.From = time.Unix(ts, 0).UTC()
		case value < prev: // 重启过：从零数起
			k.Count += int64(value)
		default:
			k.Count += int64(value - prev)
		}
		out[host] = k
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if read >= maxOOMKillRows {
		return nil, errOOMKillsCut
	}
	return out, nil
}

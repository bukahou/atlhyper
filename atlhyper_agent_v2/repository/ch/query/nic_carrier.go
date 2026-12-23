package query

import (
	"context"
	"fmt"
	"sync"
	"time"

	"AtlHyper/common/logger"
	"AtlHyper/model_v3/metrics"
)

// 网卡断过几次：内核的载波变化计数（断开、连回各加 1，开机清零）在一段时间里的增量。
//
// 所有节点共用一条查询，只扫这一个指标（表按 指标名 + 标签 + 时间 排序，读到的就是这个指标在这几天分区里的行：
// 每块网卡每天 5760 行，10 块网卡回看 24 小时约 6–12 万行），只交回「第一行 + 每次变化一行」，结果留 carrierTTL。
// 有网卡涨过时再读一次各节点的开机时刻（每个节点一条序列），用来把重启与断线分开。

const (
	metricCarrierChanges = "node_network_carrier_changes_total"
	// carrierWindow 快照里的断开次数看多长一段
	carrierWindow = 24 * time.Hour
	// carrierTTL 查一次用多久；查失败也过这么久才再试（⛔ 不让每个节点轮流等超时）
	carrierTTL = time.Minute
	// carrierStaleAfter 最后一次采样早于这么久：现在断没断过不知道
	carrierStaleAfter = 5 * time.Minute
	// maxCarrierRows 一次最多读多少行（正常是每块网卡一行，加上每次变化一行）
	maxCarrierRows = 20000
)

// carrierChange 相邻两次采样的计数不同
type carrierChange struct {
	prevAt, at  time.Time
	prev, value int64
}

// carrierSeries 一块网卡在一段时间里的计数：第一次采样的时刻、每次变化、最后一次采样的值与时刻
type carrierSeries struct {
	from, lastAt time.Time
	latest       int64
	changes      []carrierChange // 按时间先后
}

// bootTimes 一台节点这段时间里报过的开机时刻；known 为假 = 没读到（⛔ 不当成没重启过）
type bootTimes struct {
	known bool
	at    []time.Time
}

// rebootedBetween 开机时刻落在 (from, to] 里
func (b bootTimes) rebootedBetween(from, to time.Time) bool {
	for _, t := range b.at {
		if t.After(from) && !t.After(to) {
			return true
		}
	}
	return false
}

// nicCarriers 各节点各网卡的载波计数（host → iface），由 metricsRepository 持有，所有节点共用
type nicCarriers struct {
	mu        sync.Mutex
	checkedAt time.Time
	series    map[string]map[string]carrierSeries
	boots     map[string]bootTimes
}

// attachCarriers 给一台节点的各物理网卡填上最近 carrierWindow 里断过几次；没有数据的留 nil（不知道）
func (r *metricsRepository) attachCarriers(ctx context.Context, host string, nics map[string]*metrics.NodeNetwork) {
	r.carriers.mu.Lock()
	defer r.carriers.mu.Unlock()
	now := time.Now()
	if r.carriers.checkedAt.IsZero() || now.Sub(r.carriers.checkedAt) >= carrierTTL {
		r.carriers.checkedAt = now
		var err error
		if r.carriers.series, r.carriers.boots, err = r.queryCarriers(ctx, carrierWindow); err != nil {
			logger.Warn("网卡断开次数查询失败，这一轮按不知道处理", "err", err)
		}
	}
	for name, n := range nics {
		if s, ok := r.carriers.series[host][name]; ok && metrics.PhysicalNIC(name) {
			n.Carrier = carrierOf(s, n.Up, r.carriers.boots[host], carrierWindow, now)
		}
	}
}

// carrierOf 一块网卡这一段里断过几次。不知道时为 nil：没有采样、最后一次采样太早、计数涨过但读不到开机时刻
// （分不清是断线还是重启后从头数）。
//
// 重启（开机时刻落在两次采样之间）与计数变小时从新的值重新数起，这一步的差不算断线：开机连上时计数就有 1–2，
// 可能比重启前还大，只看有没有变小认不全。
// 计数的单双对应连着还是断着：现在连着，则与最新值同单双的是「连着」，从那样的值再加 1 就是一次断开
func carrierOf(s carrierSeries, up bool, boots bootTimes, window time.Duration, now time.Time) *metrics.NetworkCarrier {
	if s.lastAt.IsZero() || now.Sub(s.lastAt) > carrierStaleAfter {
		return nil
	}
	out := &metrics.NetworkCarrier{WindowSeconds: int64(window / time.Second), From: s.from}
	// 按重启、计数变小切成几段，每段里计数只增不减
	runs := [][]carrierChange{nil}
	for _, c := range s.changes {
		if c.value > c.prev && !boots.known {
			return nil
		}
		if c.value < c.prev || boots.rebootedBetween(c.prevAt, c.at) {
			runs = append(runs, nil)
			continue
		}
		runs[len(runs)-1] = append(runs[len(runs)-1], c)
	}
	for i, run := range runs {
		if len(run) == 0 {
			continue
		}
		upParity := run[0].prev & 1 // 之前几段不知道最后连没连着：按这一段开始时连着算
		if i == len(runs)-1 {
			upParity = s.latest & 1
			if !up {
				upParity ^= 1
				last := run[len(run)-1].at
				out.DownSince = &last
			}
		}
		for _, c := range run {
			if n := dropsBetween(c.prev, c.value, upParity); n > 0 {
				out.Drops += n
				out.Recent = append(out.Recent, metrics.CarrierDrop{At: c.at, After: c.prevAt, Times: n})
			}
		}
	}
	if extra := len(out.Recent) - metrics.MaxCarrierDrops; extra > 0 {
		out.Recent = out.Recent[extra:]
	}
	return out
}

// dropsBetween 计数从 from 涨到 to 之间有几步是断开（起点与 upParity 同单双的那几步）
func dropsBetween(from, to, upParity int64) int {
	steps := to - from
	if from&1 == upParity {
		return int((steps + 1) / 2)
	}
	return int(steps / 2)
}

// carrierChangesQuery 各网卡的第一次采样与每次变化（相邻两次的计数不同）；虚拟接口不读回来
func carrierChangesQuery(since time.Duration) string {
	return fmt.Sprintf(`
		SELECT host, iface, ts, value, prev_ts, prev_value, last_ts
		FROM (
			SELECT host, iface, ts, value,
			       lagInFrame(ts, 1, toInt64(0)) OVER (PARTITION BY host, iface ORDER BY ts) AS prev_ts,
			       lagInFrame(value, 1, value) OVER (PARTITION BY host, iface ORDER BY ts) AS prev_value,
			       max(ts) OVER (PARTITION BY host, iface) AS last_ts
			FROM (
				SELECT ResourceAttributes['net.host.name'] AS host,
				       Attributes['device'] AS iface,
				       toInt64(toUnixTimestamp(TimeUnix)) AS ts,
				       Value AS value
				FROM otel_metrics_sum
				WHERE MetricName = '%s'
				  AND TimeUnix >= now() - INTERVAL %d SECOND
				  AND NOT match(Attributes['device'], '%s')
			)
		)
		WHERE prev_ts = 0 OR value != prev_value
		ORDER BY host, iface, ts
		LIMIT %d`, metricCarrierChanges, int64(since/time.Second), metrics.VirtualNICPattern, maxCarrierRows)
}

// bootTimesQuery 这段时间里各节点报过的开机时刻（重启一次多一个；校时会让它前后差一两秒）
func bootTimesQuery(since time.Duration) string {
	return fmt.Sprintf(`
		SELECT ResourceAttributes['net.host.name'] AS host, toInt64(Value) AS boot
		FROM otel_metrics_gauge
		WHERE MetricName = 'node_boot_time_seconds'
		  AND TimeUnix >= now() - INTERVAL %d SECOND
		GROUP BY host, boot
		LIMIT %d`, int64(since/time.Second), maxCarrierRows)
}

// queryCarriers 查各节点各网卡的载波计数；没有一块涨过时不读开机时刻。
// 开机时刻读失败不算整体失败：没涨过的网卡照样给得出 0 次
func (r *metricsRepository) queryCarriers(ctx context.Context, since time.Duration) (map[string]map[string]carrierSeries, map[string]bootTimes, error) {
	rows, err := r.client.Query(ctx, carrierChangesQuery(since))
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	series := map[string]map[string]carrierSeries{}
	increased := false
	for rows.Next() {
		var host, iface string
		var ts, prevTS, lastTS int64
		var value, prev float64
		if err := rows.Scan(&host, &iface, &ts, &value, &prevTS, &prev, &lastTS); err != nil {
			return nil, nil, err // 少一行就会把断过的当成没断过
		}
		if series[host] == nil {
			series[host] = map[string]carrierSeries{}
		}
		s := series[host][iface]
		if prevTS == 0 {
			s.from = time.Unix(ts, 0).UTC()
		} else {
			increased = increased || value > prev
			s.changes = append(s.changes, carrierChange{prevAt: time.Unix(prevTS, 0).UTC(), at: time.Unix(ts, 0).UTC(), prev: int64(prev), value: int64(value)})
		}
		s.latest, s.lastAt = int64(value), time.Unix(lastTS, 0).UTC()
		series[host][iface] = s
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	if !increased {
		return series, nil, nil
	}
	boots, err := r.queryBootTimes(ctx, since)
	if err != nil {
		logger.Warn("节点开机时刻查询失败，计数涨过的网卡按不知道处理", "err", err)
	}
	return series, boots, nil
}

func (r *metricsRepository) queryBootTimes(ctx context.Context, since time.Duration) (map[string]bootTimes, error) {
	rows, err := r.client.Query(ctx, bootTimesQuery(since))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bootTimes{}
	for rows.Next() {
		var host string
		var boot int64
		if err := rows.Scan(&host, &boot); err != nil {
			return nil, err
		}
		out[host] = bootTimes{known: true, at: append(out[host].at, time.Unix(boot, 0).UTC())}
	}
	return out, rows.Err()
}

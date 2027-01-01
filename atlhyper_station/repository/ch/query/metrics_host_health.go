// metrics_host_health.go 每块盘的健康（SMART），与软 RAID、ZFS、内存纠错。

package query

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/common/logger"
	"AtlHyper/model/metrics"
)

const (
	// diskHealthLookback Agent 没有变也每 metrics.DiskHealthEvery 送一次全部的盘，漏一次也还看得到
	diskHealthLookback = 25 * time.Minute
	redundancyLookback = 5 * time.Minute
	// hostHealthTTL 查一次用多久，所有节点共用：盘一小时读一次，软 RAID 少了盘晚一分钟知道不要紧。失败也过这么久才再试
	hostHealthTTL     = time.Minute
	maxHostHealthRows = 50000
)

// hostHealths 各台机器（主机标识）的健康，由 metricsRepository 持有
type hostHealths struct {
	mu        sync.Mutex
	checkedAt time.Time
	byHost    map[string]*metrics.HostHealth
	// 两条查询各自这一次查到没有
	disksRead, restRead bool
}

func quoted(names []string) string { return "'" + strings.Join(names, "', '") + "'" }

// diskHealthQuery 每台机器最近送来的那一批：一批里是那台上全部的盘，时刻都一样。只看这一批，拔掉的盘、已经变了的状态才不会还在
func diskHealthQuery() string {
	return fmt.Sprintf(`
		SELECT host, name, device, model, kind, state, attribute, unread, missing, Value
		FROM (
			SELECT ResourceAttributes['net.host.name'] AS host, MetricName AS name, Attributes['%s'] AS device, Attributes['%s'] AS model,
			       Attributes['%s'] AS kind, Attributes['%s'] AS state, Attributes['%s'] AS attribute, Attributes['%s'] AS unread,
			       Attributes['%s'] AS missing, Value, TimeUnix, max(TimeUnix) OVER (PARTITION BY ResourceAttributes['net.host.name']) AS last_at
			FROM otel_metrics_gauge
			WHERE MetricName IN (%s)
			  AND TimeUnix >= now() - INTERVAL %d SECOND
		)
		WHERE TimeUnix = last_at AND host != ''
		ORDER BY host, device
		LIMIT %d`, metrics.AttrHardwareID, metrics.AttrHardwareModel, metrics.AttrDiskType, metrics.AttrHardwareState, metrics.AttrSMARTAttribute,
		metrics.AttrDiskUnread, metrics.AttrReaderMissing, quoted(metrics.DiskHealthMetrics()), int64(diskHealthLookback/time.Second), maxHostHealthRows)
}

// redundancyQuery 软 RAID、ZFS 在 gauge 那张表，内存纠错的次数在 sum 那张
func redundancyQuery() string {
	from := func(table string) string {
		return fmt.Sprintf(`
		SELECT ResourceAttributes['net.host.name'] AS host, MetricName AS name, Attributes['device'] AS device, Attributes['zpool'] AS pool,
		       Attributes['state'] AS state, Attributes['controller'] AS controller, argMax(Value, TimeUnix) AS value
		FROM %s
		WHERE MetricName IN (%s)
		  AND TimeUnix >= now() - INTERVAL %d SECOND
		GROUP BY host, name, device, pool, state, controller
		HAVING host != ''
		LIMIT %d`, table, quoted(metrics.RedundancyMetrics()), int64(redundancyLookback/time.Second), maxHostHealthRows)
	}
	return "SELECT host, name, device, pool, state, value FROM (" + from("otel_metrics_gauge") + "\n		UNION ALL" + from("otel_metrics_sum") + "\n		)"
}

// hostHealthOf 一台机器的；没有查到的写在里面，⛔ 不当成好的
func (r *metricsRepository) hostHealthOf(ctx context.Context, host string) *metrics.HostHealth {
	h := &r.healths
	h.mu.Lock()
	defer h.mu.Unlock()
	if now := time.Now(); h.checkedAt.IsZero() || now.Sub(h.checkedAt) >= hostHealthTTL {
		h.checkedAt, h.byHost = now, map[string]*metrics.HostHealth{}
		disks, rest := r.queryDiskHealth(ctx, h.byHost), r.queryRedundancy(ctx, h.byHost)
		if h.disksRead, h.restRead = disks == nil, rest == nil; disks != nil || rest != nil {
			logger.Warn("盘的健康、软 RAID、ZFS、内存纠错没有查全", "disks", disks, "rest", rest)
		}
	}
	out := metrics.HostHealth{Reader: metrics.DiskReaderSilent}
	if seen := h.byHost[host]; seen != nil {
		out = *seen
	}
	if out.RestUnread = !h.restRead; !h.disksRead {
		out.Reader, out.Disks = metrics.DiskReaderNotSeen, nil
	}
	return &out
}

func healthIn(all map[string]*metrics.HostHealth, host string) *metrics.HostHealth {
	if all[host] == nil {
		all[host] = &metrics.HostHealth{Reader: metrics.DiskReaderSilent}
	}
	return all[host]
}

func (r *metricsRepository) queryDiskHealth(ctx context.Context, out map[string]*metrics.HostHealth) error {
	rows, err := r.client.Query(ctx, diskHealthQuery())
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var host, name, device, model, kind, state, attribute, unread, missing string
		var value float64
		if err := rows.Scan(&host, &name, &device, &model, &kind, &state, &attribute, &unread, &missing, &value); err != nil {
			return err
		}
		h := healthIn(out, host)
		if h.Reader == metrics.DiskReaderSilent {
			h.Reader = metrics.DiskReaderOK
		}
		if name == metrics.MetricDiskReaderMissing {
			h.Reader = missing
			continue
		}
		if device == "" {
			continue
		}
		at := slices.IndexFunc(h.Disks, func(d metrics.DiskHealth) bool { return d.Device == device })
		if at < 0 {
			at = len(h.Disks)
			h.Disks = append(h.Disks, metrics.DiskHealth{Device: device, Model: model, Kind: kind})
		}
		h.Disks[at].Note(name, state, attribute, unread, value)
	}
	return rows.Err()
}

func (r *metricsRepository) queryRedundancy(ctx context.Context, out map[string]*metrics.HostHealth) error {
	rows, err := r.client.Query(ctx, redundancyQuery())
	if err != nil {
		return err
	}
	defer rows.Close()
	type key struct{ host, name string }
	arrays, blocks, synced := map[key]*metrics.SoftArray{}, map[key]float64{}, map[key]float64{}
	pools := map[key]string{}
	for rows.Next() {
		var host, name, device, pool, state string
		var value float64
		if err := rows.Scan(&host, &name, &device, &pool, &state, &value); err != nil {
			return err
		}
		array := func() *metrics.SoftArray {
			k := key{host, device}
			if arrays[k] == nil {
				arrays[k] = &metrics.SoftArray{Name: device}
			}
			return arrays[k]
		}
		switch name {
		case metrics.MetricArrayState:
			if value == 1 {
				array().State = state
			}
		case metrics.MetricArrayDisks:
			switch state {
			case "active":
				array().Active = int(value)
			case "failed":
				array().Failed = int(value)
			case "spare":
				array().Spare = int(value)
			}
		case metrics.MetricArrayDisksRequired:
			array().Required = int(value)
		case metrics.MetricArrayBlocks:
			blocks[key{host, device}] = value
		case metrics.MetricArrayBlocksSynced:
			synced[key{host, device}] = value
		case metrics.MetricPoolState:
			if value == 1 {
				pools[key{host, pool}] = state
			}
		case metrics.MetricMemoryCorrected, metrics.MetricMemoryUncorrected:
			h := healthIn(out, host)
			if h.Memory == nil {
				h.Memory = &metrics.MemoryErrors{}
			}
			if name == metrics.MetricMemoryCorrected { // 几个内存控制器各一份
				h.Memory.Corrected += int64(value)
			} else {
				h.Memory.Uncorrected += int64(value)
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for k, a := range arrays {
		if a.Syncing() && blocks[k] > 0 {
			a.SyncedPct = new(sqlpart.RoundTo(synced[k]/blocks[k]*100, 1))
		}
		h := healthIn(out, k.host)
		h.Arrays = append(h.Arrays, *a)
	}
	for k, state := range pools {
		h := healthIn(out, k.host)
		h.Pools = append(h.Pools, metrics.StoragePool{Name: k.name, State: state})
	}
	for _, h := range out {
		slices.SortFunc(h.Arrays, func(a, b metrics.SoftArray) int { return strings.Compare(a.Name, b.Name) })
		slices.SortFunc(h.Pools, func(a, b metrics.StoragePool) int { return strings.Compare(a.Name, b.Name) })
	}
	return nil
}

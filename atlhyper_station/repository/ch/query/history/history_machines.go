// history_machines.go 各台机器按整点小时的最低、平均、最高：主控每小时要一次，存成更长的历史。
//
// 与节点详情的历史（metrics_node_history.go）同样的算法与挑法（哪些分区、哪块主磁盘、哪个温度传感器、哪些网卡），
// 只是一次查全部机器：机器再多也是这几条查询。每项先按分钟算，再取一小时里的最低、平均、最高。

package history

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_station/repository"
	ingressquery "AtlHyper/atlhyper_station/repository/ch/query/ingress"
	nodequery "AtlHyper/atlhyper_station/repository/ch/query/node"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/atlhyper_station/sdk"
	"AtlHyper/model/command"
	"AtlHyper/model/history"
	"AtlHyper/model/metrics"
)

// maxMachineHourRows 一条查询最多几行（机器 × 小时 × 那一项有几样）
const maxMachineHourRows = 50000

type historyHoursRepository struct {
	client sdk.ClickHouseClient
	nodes  func(context.Context) (map[string]string, error) // 节点 IP → 节点名
	slo    ingressquery.IngressHistory
}

// NewHistoryHoursRepository 创建按小时统计机器与网址的查询仓库
func NewHistoryHoursRepository(client sdk.ClickHouseClient, nodeRepo repository.NodeRepository, backends repository.BackendNameSource) repository.HistoryHoursRepository {
	return &historyHoursRepository{client: client, slo: ingressquery.IngressHistoryOf(client, backends), nodes: nodequery.NodeNamesByIP(client, nodeRepo)}
}

// 一行是哪一项
const (
	machineCPU    = "cpu"
	machineMemory = "memory"
	machineLoad   = "load"
	machineTemp   = "temp"
	machineRx     = "rx"
	machineTx     = "tx"
	machineRead   = "read"
	machineWrite  = "write"
	machineMount  = "mount"
)

const (
	machineHost   = "ResourceAttributes['net.host.name'] AS host"
	machineMinute = "toStartOfInterval(TimeUnix, INTERVAL 60 SECOND) AS ts"
	machineRange  = "TimeUnix >= ? AND TimeUnix < ?"
)

// machineBandsSQL 各台机器每小时、每样（name：网卡方向、盘、挂载点、传感器）的最低、平均、最高与份数。
// minutes 交回 ts、host、kind、name、v
func machineBandsSQL(minutes string, background bool) string {
	settings := ""
	if background {
		settings = backgroundSettings
	}
	return fmt.Sprintf(`
		SELECT toStartOfInterval(ts, INTERVAL 3600 SECOND) AS hour, host, kind, name, min(v), avg(v), max(v), toInt64(count())
		FROM (%s
		)
		GROUP BY hour, host, kind, name
		LIMIT %d%s`, minutes, maxMachineHourRows, settings)
}

// machineMinutes 几项各自按分钟的读数（每条一组起止参数）
var machineMinutes = []string{
	// CPU 用了多少 = 1 − 空闲（同 cpuHistoryQuery）
	`
			SELECT ts, host, '` + machineCPU + `' AS kind, '' AS name, (1 - sumIf(delta, mode = 'idle') / sum(delta)) * 100 AS v
			FROM (
				SELECT ` + machineMinute + `, ` + machineHost + `, Attributes['mode'] AS mode, max(Value) - min(Value) AS delta
				FROM otel_metrics_sum
				WHERE MetricName = 'node_cpu_seconds_total' AND ` + machineRange + `
				GROUP BY ts, host, mode, Attributes['cpu']
				HAVING delta > 0
			)
			GROUP BY ts, host
			HAVING sum(delta) > 0`,
	`
			SELECT ` + machineMinute + `, ` + machineHost + `, '` + machineMemory + `' AS kind, '' AS name,
			       (1 - avgIf(Value, MetricName = 'node_memory_MemAvailable_bytes') / avgIf(Value, MetricName = 'node_memory_MemTotal_bytes')) * 100 AS v
			FROM otel_metrics_gauge
			WHERE MetricName IN ('node_memory_MemTotal_bytes', 'node_memory_MemAvailable_bytes') AND ` + machineRange + `
			GROUP BY ts, host
			HAVING avgIf(Value, MetricName = 'node_memory_MemTotal_bytes') > 0 AND countIf(MetricName = 'node_memory_MemAvailable_bytes') > 0`,
	`
			SELECT ` + machineMinute + `, ` + machineHost + `, '` + machineLoad + `' AS kind, '' AS name, avg(Value) AS v
			FROM otel_metrics_gauge
			WHERE MetricName = '` + metricMachineLoad + `' AND ` + machineRange + `
			GROUP BY ts, host`,
	// 温度按每次读数，不先平均：几秒的冲高正是「最高」要留下的（同节点历史的 tempMax）
	`
			SELECT TimeUnix AS ts, ` + machineHost + `, '` + machineTemp + `' AS kind, Attributes['chip'] AS name, Value AS v
			FROM otel_metrics_gauge
			WHERE MetricName = 'node_hwmon_temp_celsius' AND ` + machineRange,
	// 各网卡（不算 lo）合起来（同 networkHistoryQuery）
	`
			SELECT ts, host, kind, '' AS name, sum(rate) AS v
			FROM (
				SELECT ` + machineMinute + `, ` + machineHost + `, if(MetricName = 'node_network_receive_bytes_total', '` + machineRx + `', '` + machineTx + `') AS kind,
				       ` + sqlpart.CounterRateExpr + ` AS rate
				FROM otel_metrics_sum
				WHERE MetricName IN ('node_network_receive_bytes_total', 'node_network_transmit_bytes_total') AND Attributes['device'] != 'lo' AND ` + machineRange + `
				GROUP BY ts, host, kind, Attributes['device']
				HAVING ` + sqlpart.TwoSamples + `
			)
			GROUP BY ts, host, kind`,
	// 每块盘的读写（同 diskIOHistoryQuery，各块都要）
	`
			SELECT ` + machineMinute + `, ` + machineHost + `, if(MetricName = 'node_disk_read_bytes_total', '` + machineRead + `', '` + machineWrite + `') AS kind,
			       Attributes['device'] AS name, ` + sqlpart.CounterRateExpr + ` AS v
			FROM otel_metrics_sum
			WHERE MetricName IN ('node_disk_read_bytes_total', 'node_disk_written_bytes_total') AND ` + machineRange + `
			GROUP BY ts, host, kind, name
			HAVING ` + sqlpart.TwoSamples,
	// 每个挂载点用了多少（同 diskFullestHistoryQuery 的分区）
	`
			SELECT ` + machineMinute + `, ` + machineHost + `, '` + machineMount + `' AS kind, Attributes['mountpoint'] AS name,
			       (1 - avgIf(Value, MetricName = 'node_filesystem_avail_bytes') / avgIf(Value, MetricName = 'node_filesystem_size_bytes')) * 100 AS v
			FROM otel_metrics_gauge
			WHERE MetricName IN ('node_filesystem_size_bytes', 'node_filesystem_avail_bytes') AND ` + machineRange + ` AND ` + nodequery.MountedFilesystemCondition + `
			GROUP BY ts, host, name
			HAVING avgIf(Value, MetricName = 'node_filesystem_size_bytes') > 0 AND countIf(MetricName = 'node_filesystem_avail_bytes') > 0`,
}

// metricMachineLoad 每台机器每次抓取恰好一行，也拿它数收到了几份
const metricMachineLoad = "node_load1"

// machineCapacitySQL 各台这段时间里内存多大、挂着哪些盘、各多大
var machineCapacitySQL = `
		SELECT ` + machineHost + `, if(MetricName = 'node_memory_MemTotal_bytes', '` + machineMemory + `', '` + machineMount + `') AS kind,
		       Attributes['mountpoint'] AS mount, Attributes['device'] AS device, max(Value)
		FROM otel_metrics_gauge
		WHERE MetricName IN ('node_memory_MemTotal_bytes', 'node_filesystem_size_bytes') AND ` + machineRange + `
		  AND (MetricName = 'node_memory_MemTotal_bytes' OR (` + nodequery.MountedFilesystemCondition + `))
		GROUP BY host, kind, mount, device
		LIMIT ` + fmt.Sprint(maxMachineHourRows)

// machineChipsSQL 各台的传感器 → 可读名（认哪些是 CPU 的）
var machineChipsSQL = `
		SELECT DISTINCT ` + machineHost + `, Attributes['chip'], Attributes['chip_name']
		FROM otel_metrics_gauge
		WHERE MetricName = 'node_hwmon_chip_names' AND ` + machineRange + `
		LIMIT ` + fmt.Sprint(maxMachineHourRows)

// machineFacts 一台机器这段时间里不按小时变的
type machineFacts struct {
	memoryBytes int64
	disks       []metrics.NodeDisk
	chips       map[string]string
}

type machineHourKey struct {
	host string
	hour int64
}

// MachineHours 见 repository.HistoryHoursRepository。有一条没查到就整个算失败：存下来就改不了了，不存半份
func (r *historyHoursRepository) MachineHours(ctx context.Context, rng command.HourRange, background bool) ([]history.MachineHour, bool, error) {
	args := []any{rng.From.UTC(), rng.To.UTC()}
	facts, err := r.machineFacts(ctx, args)
	if err != nil {
		return nil, false, err
	}
	names, err := r.nodes(ctx)
	if err != nil {
		names = nil // 拿不到节点列表时按主机标识原样当节点名（同 CapacityDaily）
	}
	byKey := map[machineHourKey]*machineRows{}
	for _, minutes := range machineMinutes {
		n := 0
		err := r.scan(ctx, machineBandsSQL(minutes, background), args, func(scan func(...any) error) error {
			var at time.Time
			var host, kind, name string
			var b history.Band
			if err := scan(&at, &host, &kind, &name, &b.Lo, &b.Avg, &b.Hi, &b.N); err != nil {
				return err
			}
			n++
			key := machineHourKey{host, at.Unix()}
			if byKey[key] == nil {
				byKey[key] = &machineRows{}
			}
			byKey[key].add(kind, name, b)
			return nil
		})
		if err != nil {
			return nil, false, err
		}
		if n >= maxMachineHourRows {
			return nil, true, nil
		}
	}
	out := make([]history.MachineHour, 0, len(byKey))
	for key, rows := range byKey {
		out = append(out, rows.hour(key.hour, nodequery.NodeNameOfHost(key.host, names), facts[key.host]))
	}
	slices.SortFunc(out, func(a, b history.MachineHour) int {
		return cmp.Or(cmp.Compare(a.Hour, b.Hour), strings.Compare(a.Node, b.Node))
	})
	return out, false, nil
}

func (r *historyHoursRepository) machineFacts(ctx context.Context, args []any) (map[string]*machineFacts, error) {
	facts := map[string]*machineFacts{}
	of := func(host string) *machineFacts {
		if facts[host] == nil {
			facts[host] = &machineFacts{chips: map[string]string{}}
		}
		return facts[host]
	}
	err := r.scan(ctx, machineCapacitySQL, args, func(scan func(...any) error) error {
		var host, kind, mount, device string
		var bytes float64
		if err := scan(&host, &kind, &mount, &device, &bytes); err != nil {
			return err
		}
		if kind == machineMemory {
			of(host).memoryBytes = int64(bytes)
			return nil
		}
		of(host).disks = append(of(host).disks, metrics.NodeDisk{MountPoint: mount, Device: device, TotalBytes: int64(bytes)})
		return nil
	})
	if err != nil {
		return nil, err
	}
	return facts, r.scan(ctx, machineChipsSQL, args, func(scan func(...any) error) error {
		var host, chip, name string
		if err := scan(&host, &chip, &name); err != nil {
			return err
		}
		of(host).chips[chip] = name
		return nil
	})
}

// scan 跑一条查询，一行一行交给 one；有一行读不了就算失败（少一行就是少算）
func (r *historyHoursRepository) scan(ctx context.Context, query string, args []any, one func(scan func(...any) error) error) error {
	rows, err := r.client.Query(ctx, query, args...)
	if err != nil {
		return fmt.Errorf("按小时统计机器与入口: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		if err := one(rows.Scan); err != nil {
			return fmt.Errorf("读按小时的机器与入口: %w", err)
		}
	}
	return rows.Err()
}

// countSamples 每个整点一个指标收到了几份
func (r *historyHoursRepository) countSamples(ctx context.Context, table, metric string, rng command.HourRange) ([]history.HourCount, error) {
	out := []history.HourCount{}
	err := r.scan(ctx, fmt.Sprintf(`
		SELECT toStartOfInterval(TimeUnix, INTERVAL 3600 SECOND) AS hour, toInt64(count())
		FROM %s
		WHERE MetricName = '%s' AND %s
		GROUP BY hour
		ORDER BY hour`, table, metric, machineRange), []any{rng.From.UTC(), rng.To.UTC()}, func(scan func(...any) error) error {
		var at time.Time
		var n int64
		err := scan(&at, &n)
		out = append(out, history.HourCount{Hour: at.Unix(), Count: n})
		return err
	})
	return out, err
}

// MachineCounts 见 repository.HistoryHoursRepository
func (r *historyHoursRepository) MachineCounts(ctx context.Context, rng command.HourRange) ([]history.HourCount, error) {
	return r.countSamples(ctx, "otel_metrics_gauge", metricMachineLoad, rng)
}

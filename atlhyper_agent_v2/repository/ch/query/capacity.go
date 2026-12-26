// capacity.go 容量（S6）的两份原料：节点内存、节点各分区与 PVC 每天的最大用量、各容器在窗口内的 P95 与最大值。
//
// dev 与 prod 共用 ClickHouse：每条查询都带时间窗与 LIMIT；两条查询都只在 Master 的容量计算
// （几小时一次）里调用，不在页面请求路径上。
package query

import (
	"context"
	"fmt"
	"strings"
	"time"

	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/model_v3/command"
	"AtlHyper/model_v3/metrics"
)

// 结果行数的上限：节点 × 天、PVC × 天、Pod × 容器（超过时截断，宁少不卡）
const (
	capacityDailyLimit = 50000 // 节点 / PVC × 天；到了上限时结果标 Truncated
	capacityUsageLimit = 20000
)

type capacityRepository struct {
	client sdk.ClickHouseClient
	// ips 复用指标仓库的 IP → 节点名映射（节点内存按 net.host.name 记，早期写的是节点 IP）
	ips *metricsRepository
}

// NewCapacityQueryRepository 创建容量查询仓库；nodeRepo 用于把主机标识对回节点名
func NewCapacityQueryRepository(client sdk.ClickHouseClient, nodeRepo repository.NodeRepository) repository.CapacityQueryRepository {
	return &capacityRepository{client: client, ips: &metricsRepository{client: client, nodeRepo: nodeRepo, ipMapTTL: 5 * time.Minute}}
}

// nodeMemoryDailyQuery 节点内存每天的最大用量：先按 5 分钟平均（同一时刻的总量与可用量配对，也压掉单点毛刺），再取当天最大
func nodeMemoryDailyQuery() string {
	return `
		SELECT host, day, max(used) AS max_used, max(total) AS max_total
		FROM (
			SELECT ResourceAttributes['net.host.name'] AS host,
			       toString(toDate(TimeUnix, 'UTC')) AS day,
			       toStartOfFiveMinutes(TimeUnix) AS bucket,
			       avgIf(Value, MetricName = 'node_memory_MemTotal_bytes') AS total,
			       avgIf(Value, MetricName = 'node_memory_MemAvailable_bytes') AS avail,
			       countIf(MetricName = 'node_memory_MemAvailable_bytes') AS n_avail,
			       (1 - avail / total) * 100 AS used
			FROM otel_metrics_gauge
			WHERE MetricName IN ('node_memory_MemTotal_bytes', 'node_memory_MemAvailable_bytes')
			  AND TimeUnix >= now() - INTERVAL ? SECOND
			GROUP BY host, day, bucket
			HAVING total > 0 AND n_avail > 0
		)
		GROUP BY host, day
		ORDER BY host, day
		LIMIT ` + fmt.Sprint(capacityDailyLimit)
}

// diskDailyQuery 节点各分区每天已用比例的最大值：先按 5 分钟平均（同一时刻的容量与剩余配对），再取当天最大。
// 只看已挂载的真实文件系统（与节点详情的分区同一个过滤）；各分区都交回，主磁盘由 Master 按 metrics.PrimaryDiskIndex 挑
func diskDailyQuery() string {
	return `
		SELECT host, mp, dev, fs, day, max(used) AS max_used, max(total) AS max_total
		FROM (
			SELECT ResourceAttributes['net.host.name'] AS host,
			       Attributes['mountpoint'] AS mp,
			       Attributes['device'] AS dev,
			       Attributes['fstype'] AS fs,
			       toString(toDate(TimeUnix, 'UTC')) AS day,
			       toStartOfFiveMinutes(TimeUnix) AS bucket,
			       avgIf(Value, MetricName = 'node_filesystem_size_bytes') AS total,
			       avgIf(Value, MetricName = 'node_filesystem_avail_bytes') AS avail,
			       countIf(MetricName = 'node_filesystem_avail_bytes') AS n_avail,
			       (1 - avail / total) * 100 AS used
			FROM otel_metrics_gauge
			WHERE MetricName IN ('node_filesystem_size_bytes', 'node_filesystem_avail_bytes')
			  AND TimeUnix >= now() - INTERVAL ? SECOND
			  AND ` + mountedFilesystemCondition + `
			GROUP BY host, mp, dev, fs, day, bucket
			HAVING total > 0 AND n_avail > 0
		)
		GROUP BY host, mp, dev, fs, day
		ORDER BY host, mp, dev, day
		LIMIT ` + fmt.Sprint(capacityDailyLimit)
}

// volumeDailyQuery PVC 每天已用的最大值（一个 PVC 挂在几台机器上时每台各报一份，平均后是同一个数）
// 外层的别名不能与子查询的列同名：ClickHouse 解析 max(capacity - avail) 时会先用同层的别名，成了聚合套聚合（错误 184）
func volumeDailyQuery() string {
	return `
		SELECT ns, pvc, day, max(capacity - avail) AS max_used, max(capacity) AS max_capacity
		FROM (
			SELECT ResourceAttributes['` + KubeletAttrNamespace + `'] AS ns,
			       ResourceAttributes['` + KubeletAttrPVC + `'] AS pvc,
			       toString(toDate(TimeUnix, 'UTC')) AS day,
			       toStartOfFiveMinutes(TimeUnix) AS bucket,
			       avgIf(Value, MetricName = '` + KubeletVolumeCapacity + `') AS capacity,
			       avgIf(Value, MetricName = '` + KubeletVolumeAvailable + `') AS avail,
			       countIf(MetricName = '` + KubeletVolumeAvailable + `') AS n_avail
			FROM otel_metrics_gauge
			WHERE MetricName IN ('` + KubeletVolumeCapacity + `', '` + KubeletVolumeAvailable + `')
			  AND TimeUnix >= now() - INTERVAL ? SECOND
			  AND ResourceAttributes['` + KubeletAttrPVC + `'] != ''
			GROUP BY ns, pvc, day, bucket
			HAVING capacity > 0 AND n_avail > 0
		)
		GROUP BY ns, pvc, day
		ORDER BY ns, pvc, day
		LIMIT ` + fmt.Sprint(capacityDailyLimit)
}

// containerUsageQuery 各容器在窗口内的 P95 与最大值（kubeletstats 每 30 秒一个点），
// 以及 CPU、内存各自有读数的整点小时（小时号 = Unix 秒 / 3600；同一次扫描里算，每组最多 maxHours 个，窗口有多少小时就够）
func containerUsageQuery(maxHours int) string {
	hour := `toUInt64(intDiv(toUnixTimestamp(TimeUnix), 3600))`
	return `
		SELECT ResourceAttributes['` + KubeletAttrNamespace + `'] AS ns,
		       ResourceAttributes['` + KubeletAttrPod + `'] AS pod,
		       ResourceAttributes['` + KubeletAttrContainer + `'] AS ctr,
		       quantileIf(0.95)(Value, MetricName = '` + KubeletContainerCPU + `') AS cpu_p95,
		       maxIf(Value, MetricName = '` + KubeletContainerCPU + `') AS cpu_max,
		       quantileIf(0.95)(Value, MetricName = '` + KubeletContainerMemory + `') AS mem_p95,
		       maxIf(Value, MetricName = '` + KubeletContainerMemory + `') AS mem_max,
		       min(TimeUnix) AS first_at,
		       max(TimeUnix) AS last_at,
		       groupUniqArrayIf(` + fmt.Sprint(maxHours) + `)(` + hour + `, MetricName = '` + KubeletContainerCPU + `') AS cpu_hours,
		       groupUniqArrayIf(` + fmt.Sprint(maxHours) + `)(` + hour + `, MetricName = '` + KubeletContainerMemory + `') AS mem_hours
		FROM otel_metrics_gauge
		WHERE MetricName IN ('` + KubeletContainerCPU + `', '` + KubeletContainerMemory + `')
		  AND TimeUnix >= now() - INTERVAL ? SECOND
		  AND ResourceAttributes['` + KubeletAttrContainer + `'] != ''
		GROUP BY ns, pod, ctr
		ORDER BY ns, pod, ctr
		LIMIT ` + fmt.Sprint(capacityUsageLimit)
}

// CapacityDaily 见 repository.CapacityQueryRepository
func (r *capacityRepository) CapacityDaily(ctx context.Context, since time.Duration) (*metrics.CapacityDaily, error) {
	out := &metrics.CapacityDaily{Nodes: []metrics.NodeMemoryDay{}, Volumes: []metrics.VolumeDay{}, Disks: []metrics.NodeDiskDay{}}
	sec := sinceSeconds(since)

	ipMap, err := r.ips.getIPMap(ctx)
	if err != nil {
		ipMap = nil // 拿不到节点列表时按主机标识原样当节点名（当前采集器写的就是节点名）
	}
	rows, err := r.client.Query(ctx, nodeMemoryDailyQuery(), sec)
	if err != nil {
		return nil, fmt.Errorf("查节点内存每天的最大值: %w", err)
	}
	for rows.Next() {
		var host, day string
		var maxUsed, total float64
		if err := rows.Scan(&host, &day, &maxUsed, &total); err != nil {
			rows.Close()
			return nil, err
		}
		out.Nodes = append(out.Nodes, metrics.NodeMemoryDay{Node: nodeNameOfHost(host, ipMap), Day: day, MaxPct: maxUsed, TotalBytes: int64(total)})
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return nil, err
	}

	if out.Disks, err = r.diskDaily(ctx, sec, ipMap); err != nil {
		return nil, err
	}

	rows, err = r.client.Query(ctx, volumeDailyQuery(), sec)
	if err != nil {
		return nil, fmt.Errorf("查 PVC 每天的最大用量: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var ns, pvc, day string
		var used, capacity float64
		if err := rows.Scan(&ns, &pvc, &day, &used, &capacity); err != nil {
			return nil, err
		}
		out.Volumes = append(out.Volumes, metrics.VolumeDay{Namespace: ns, PVC: pvc, Day: day, MaxUsedBytes: int64(used), CapacityBytes: int64(capacity)})
	}
	out.Truncated = len(out.Nodes) >= capacityDailyLimit || len(out.Volumes) >= capacityDailyLimit || len(out.Disks) >= capacityDailyLimit
	return out, rows.Err()
}

// diskDaily 节点各分区每天的最大值（主机标识按节点列表换成节点名）
func (r *capacityRepository) diskDaily(ctx context.Context, sec int64, ipMap map[string]string) ([]metrics.NodeDiskDay, error) {
	rows, err := r.client.Query(ctx, diskDailyQuery(), sec)
	if err != nil {
		return nil, fmt.Errorf("查节点各分区每天的最大值: %w", err)
	}
	defer rows.Close()
	out := []metrics.NodeDiskDay{}
	for rows.Next() {
		var d metrics.NodeDiskDay
		var host string
		var maxUsed, total float64
		if err := rows.Scan(&host, &d.Mount, &d.Device, &d.FSType, &d.Day, &maxUsed, &total); err != nil {
			return nil, err
		}
		d.Node, d.MaxPct, d.TotalBytes = nodeNameOfHost(host, ipMap), maxUsed, int64(total)
		out = append(out, d)
	}
	return out, rows.Err()
}

// volumeNowWindow 「现在的用量」往回看多久：kubelet 统计每 30 秒左右一次，留出几次上报
const volumeNowWindow = 5 * time.Minute

// volumeNowLimit 一轮最多几个 PVC（远多于正常集群）
const volumeNowLimit = 20000

// volumeNowQuery 各 PVC 现在的用量：每个 Pod 取最近一次的容量与剩余，再按 PVC 取最大。
// 外层别名不与子查询的列同名（同名时 ClickHouse 先用同层别名，成了聚合套聚合）
func volumeNowQuery() string {
	return `
		SELECT ns, pvc, max(capacity - avail) AS used_bytes, max(capacity) AS capacity_bytes
		FROM (
			SELECT ResourceAttributes['` + KubeletAttrNamespace + `'] AS ns,
			       ResourceAttributes['` + KubeletAttrPVC + `'] AS pvc,
			       ResourceAttributes['` + KubeletAttrPod + `'] AS pod,
			       argMaxIf(Value, TimeUnix, MetricName = '` + KubeletVolumeCapacity + `') AS capacity,
			       argMaxIf(Value, TimeUnix, MetricName = '` + KubeletVolumeAvailable + `') AS avail,
			       countIf(MetricName = '` + KubeletVolumeCapacity + `') AS n_cap,
			       countIf(MetricName = '` + KubeletVolumeAvailable + `') AS n_avail
			FROM otel_metrics_gauge
			WHERE MetricName IN ('` + KubeletVolumeCapacity + `', '` + KubeletVolumeAvailable + `')
			  AND TimeUnix >= now() - INTERVAL ? SECOND
			  AND ResourceAttributes['` + KubeletAttrPVC + `'] != ''
			GROUP BY ns, pvc, pod
			HAVING n_cap > 0 AND n_avail > 0 AND capacity > 0
		)
		GROUP BY ns, pvc
		ORDER BY ns, pvc
		LIMIT ` + fmt.Sprint(volumeNowLimit)
}

// LatestVolumeUsage 见 repository.VolumeNowRepository
func (r *capacityRepository) LatestVolumeUsage(ctx context.Context) ([]metrics.VolumeUsageNow, error) {
	rows, err := r.client.Query(ctx, volumeNowQuery(), int64(volumeNowWindow/time.Second))
	if err != nil {
		return nil, fmt.Errorf("查各 PVC 现在的用量: %w", err)
	}
	defer rows.Close()
	out := []metrics.VolumeUsageNow{}
	for rows.Next() {
		var v metrics.VolumeUsageNow
		var used, capacity float64
		if err := rows.Scan(&v.Namespace, &v.PVC, &used, &capacity); err != nil {
			return nil, err
		}
		v.UsedBytes, v.CapacityBytes = int64(used), int64(capacity)
		out = append(out, v)
	}
	return out, rows.Err()
}

// volumeSeriesQuery 一个命名空间里各 PVC 按格的用量（每格先按 Pod 平均、再按 PVC 取最大）；withPVC 时只看一个
func volumeSeriesQuery(withPVC bool) string {
	pvcCond := ""
	if withPVC {
		pvcCond = " AND ResourceAttributes['" + KubeletAttrPVC + "'] = ?"
	}
	return `
		SELECT ns, pvc, bucket, max(capacity - avail) AS used_bytes, max(capacity) AS capacity_bytes
		FROM (
			SELECT ResourceAttributes['` + KubeletAttrNamespace + `'] AS ns,
			       ResourceAttributes['` + KubeletAttrPVC + `'] AS pvc,
			       ResourceAttributes['` + KubeletAttrPod + `'] AS pod,
			       toStartOfInterval(TimeUnix, INTERVAL ? SECOND) AS bucket,
			       avgIf(Value, MetricName = '` + KubeletVolumeCapacity + `') AS capacity,
			       avgIf(Value, MetricName = '` + KubeletVolumeAvailable + `') AS avail,
			       countIf(MetricName = '` + KubeletVolumeAvailable + `') AS n_avail
			FROM otel_metrics_gauge
			WHERE MetricName IN ('` + KubeletVolumeCapacity + `', '` + KubeletVolumeAvailable + `')
			  AND TimeUnix >= now() - INTERVAL ? SECOND
			  AND ResourceAttributes['` + KubeletAttrNamespace + `'] = ?
			  AND ResourceAttributes['` + KubeletAttrPVC + `'] != ''` + pvcCond + `
			GROUP BY ns, pvc, pod, bucket
			HAVING capacity > 0 AND n_avail > 0
		)
		GROUP BY ns, pvc, bucket
		ORDER BY ns, pvc, bucket
		LIMIT ` + fmt.Sprint(command.MaxVolumeSeriesPVCs*command.MaxVolumeSeriesBuckets)
}

// VolumeSeries 见 repository.CapacityQueryRepository：最多 command.MaxVolumeSeriesPVCs 个 PVC（按名字排在前的）
func (r *capacityRepository) VolumeSeries(ctx context.Context, namespace, pvc string, since, step time.Duration) ([]metrics.VolumeSeries, error) {
	args := []any{int64(step / time.Second), sinceSeconds(since), namespace}
	if pvc != "" {
		args = append(args, pvc)
	}
	rows, err := r.client.Query(ctx, volumeSeriesQuery(pvc != ""), args...)
	if err != nil {
		return nil, fmt.Errorf("查 PVC 用量曲线: %w", err)
	}
	defer rows.Close()
	out := []metrics.VolumeSeries{}
	for rows.Next() {
		var ns, name string
		var at time.Time
		var used, capacity float64
		if err := rows.Scan(&ns, &name, &at, &used, &capacity); err != nil {
			return nil, err
		}
		if n := len(out); n == 0 || out[n-1].PVC != name {
			if n == command.MaxVolumeSeriesPVCs {
				continue
			}
			out = append(out, metrics.VolumeSeries{Namespace: ns, PVC: name, Points: []metrics.VolumePoint{}})
		}
		last := &out[len(out)-1]
		last.Points = append(last.Points, metrics.VolumePoint{At: at.UTC(), UsedBytes: int64(used), CapacityBytes: int64(capacity)})
	}
	return out, rows.Err()
}

// CapacityUsage 见 repository.CapacityQueryRepository；带上最近一天各容器被限流的情况（另查一次）
func (r *capacityRepository) CapacityUsage(ctx context.Context, since time.Duration) ([]metrics.ContainerUsage, error) {
	rows, err := r.client.Query(ctx, containerUsageQuery(usageMaxHours(since)), sinceSeconds(since))
	if err != nil {
		return nil, fmt.Errorf("查容器的实际用量: %w", err)
	}
	defer rows.Close()
	out := []metrics.ContainerUsage{}
	for rows.Next() {
		var u metrics.ContainerUsage
		var cpuP95, cpuMax, memP95, memMax float64
		var first, last time.Time
		var cpuHours, memHours []uint64
		if err := rows.Scan(&u.Namespace, &u.Pod, &u.Container, &cpuP95, &cpuMax, &memP95, &memMax, &first, &last, &cpuHours, &memHours); err != nil {
			return nil, err
		}
		u.CPUP95, u.CPUMax, u.MemP95, u.MemMax = cpuP95, cpuMax, int64(memP95), int64(memMax)
		u.FirstAt, u.LastAt = first.UTC().Format(time.RFC3339), last.UTC().Format(time.RFC3339)
		u.Sampled = &metrics.UsageSampled{CPU: HourSpans(cpuHours), Memory: HourSpans(memHours)}
		out = append(out, u)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	r.addUsageThrottling(ctx, out)
	return out, nil
}

// nodeNameOfHost 主机标识 → 节点名：标识是节点 IP 时按节点列表换成名字，否则标识就是节点名
func nodeNameOfHost(host string, ipToName map[string]string) string {
	if name := ipToName[host]; name != "" {
		return name
	}
	return host
}

// kubeletStatsCollectedQuery 近 15 分钟采到了哪些 kubelet 用量
func kubeletStatsCollectedQuery() string {
	names := append(volumeMetricNames(), KubeletStatsMetrics...)
	return "SELECT DISTINCT MetricName FROM otel_metrics_gauge WHERE MetricName IN ('" + strings.Join(names, "', '") +
		"') AND TimeUnix > now() - INTERVAL " + metricsCollectedWindow
}

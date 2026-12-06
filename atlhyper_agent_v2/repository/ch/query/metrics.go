package query

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"AtlHyper/atlhyper_agent_v2/model"
	"AtlHyper/atlhyper_agent_v2/repository"
	"AtlHyper/atlhyper_agent_v2/sdk"
	"AtlHyper/common/logger"
	"AtlHyper/model_v3/metrics"
)

// metricsRepository Metrics 查询仓库
type metricsRepository struct {
	client   sdk.ClickHouseClient
	nodeRepo repository.NodeRepository

	// IP → NodeName 缓存
	ipMapMu   sync.RWMutex
	ipMap     map[string]string
	ipMapTime time.Time
	ipMapTTL  time.Duration

	// ClickHouse 里近期有数据的主机标识（net.host.name）缓存；全节点采集每轮都会刷新它
	hostIDsMu   sync.RWMutex
	hostIDs     []string
	hostIDsTime time.Time
}

// hostIDsTTL 主机标识缓存的有效期。标识只随 Collector 配置变化，全节点采集每轮也会刷新。
const hostIDsTTL = time.Minute

// NewMetricsQueryRepository 创建 Metrics 查询仓库
//
// nodeRepo 用于 IP→NodeName 映射（K8s Node 的 InternalIP → Node.Name）
func NewMetricsQueryRepository(client sdk.ClickHouseClient, nodeRepo repository.NodeRepository) repository.MetricsQueryRepository {
	return &metricsRepository{
		client:   client,
		nodeRepo: nodeRepo,
		ipMapTTL: 5 * time.Minute,
	}
}

// ListAllNodeMetrics 获取所有节点的指标快照
func (r *metricsRepository) ListAllNodeMetrics(ctx context.Context) ([]metrics.NodeMetrics, error) {
	ipMap, err := r.getIPMap(ctx)
	if err != nil {
		return nil, fmt.Errorf("get IP map: %w", err)
	}

	// 获取所有有数据的节点的主机标识
	ips, err := r.listActiveHostIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list active nodes: %w", err)
	}
	r.rememberHostIDs(ips)

	// 节点间并行采集（限并发 4）。
	// 旧实现串行迭代且共享一个 context 超时：ClickHouse 一慢，
	// 排在后面的节点全部被 deadline 取消（2026-08-29 压测实况：
	// 7 节点里前 2 个有数据、后 5 个全零）。并行后所有节点公平
	// 分享同一个时间窗，慢也是一起慢，不再有位置歧视。
	ipByName := nodeIPByName(ipMap)
	sem := make(chan struct{}, 4)
	var wg sync.WaitGroup
	var mu sync.Mutex
	result := make([]metrics.NodeMetrics, 0, len(ips))
	for _, ip := range ips {
		nodeName := ipMap[ip]
		if nodeName == "" {
			nodeName = ip
		}
		wg.Add(1)
		go func(ip, nodeName string) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			nm, err := r.buildNodeMetrics(ctx, ip, nodeName)
			if err != nil || nm == nil {
				return
			}
			// host 标识是主机名，真实 IP 从 K8s 节点信息反查；查不到留空
			//（空可在前端隐藏，错值会误导）
			nm.NodeIP = ipByName[nodeName]
			mu.Lock()
			result = append(result, *nm)
			mu.Unlock()
		}(ip, nodeName)
	}
	wg.Wait()
	// 并发完成顺序不定，按节点名排序保证输出稳定
	sort.Slice(result, func(i, j int) bool { return result[i].NodeName < result[j].NodeName })
	return result, nil
}

// GetNodeMetrics 获取单节点指标快照
func (r *metricsRepository) GetNodeMetrics(ctx context.Context, nodeName string) (*metrics.NodeMetrics, error) {
	return r.buildNodeMetrics(ctx, r.resolveHostID(ctx, nodeName), nodeName)
}

// GetNodeMetricsSeries 获取单指标时序数据
func (r *metricsRepository) GetNodeMetricsSeries(ctx context.Context, nodeName string, metric string, since time.Duration) ([]metrics.Point, error) {
	hostID := r.resolveHostID(ctx, nodeName)
	sec := sinceSeconds(since)

	// 根据指标类型判断查询方式
	switch {
	case isCounterMetric(metric):
		return r.queryCounterSeries(ctx, hostID, metric, sec)
	default:
		return r.queryGaugeSeries(ctx, hostID, metric, sec)
	}
}

// GetMetricsSummary 获取集群节点指标概览
//
// ⚠️ 这是一次完整的全节点扫描（8 节点 × 17 条 SQL）。快照路径已改为从同周期的
// ListAllNodeMetrics 结果直接派生（metrics.SummarizeNodes），本方法只留给
// Command 按需查询；⛔ 不要在同一周期里既调它又调 ListAllNodeMetrics。
func (r *metricsRepository) GetMetricsSummary(ctx context.Context) (*metrics.Summary, error) {
	all, err := r.ListAllNodeMetrics(ctx)
	if err != nil {
		return nil, err
	}
	return metrics.SummarizeNodes(all), nil
}

// =============================================================================
// IP → NodeName 映射
// =============================================================================

// getIPMap 获取 IP→NodeName 映射（带缓存）
func (r *metricsRepository) getIPMap(ctx context.Context) (map[string]string, error) {
	r.ipMapMu.RLock()
	if r.ipMap != nil && time.Since(r.ipMapTime) < r.ipMapTTL {
		m := r.ipMap
		r.ipMapMu.RUnlock()
		return m, nil
	}
	r.ipMapMu.RUnlock()

	r.ipMapMu.Lock()
	defer r.ipMapMu.Unlock()

	// Double-check
	if r.ipMap != nil && time.Since(r.ipMapTime) < r.ipMapTTL {
		return r.ipMap, nil
	}

	nodes, err := r.nodeRepo.List(ctx, model.ListOptions{})
	if err != nil {
		return nil, err
	}

	m := make(map[string]string, len(nodes))
	for _, n := range nodes {
		if n.Addresses.InternalIP != "" {
			m[n.Addresses.InternalIP] = n.GetName()
		}
	}

	r.ipMap = m
	r.ipMapTime = time.Now()
	return m, nil
}

// =============================================================================
// 主机标识：节点在 ClickHouse 里的 ResourceAttributes['net.host.name']
// =============================================================================
//
// 标识由 Collector 给 node-exporter 打的 instance 标签决定（当前是 K8s 节点名，早期是节点 IP），
// 不受本项目控制。按节点查询必须用 ClickHouse 里实际出现的写法，否则 SQL 成功、返回 0 行。

// resolveHostID 返回节点在 ClickHouse 里的主机标识。
// 节点 IP 只用于识别「标识是 IP」的写法；K8s 节点列表取不到时按节点名查。
func (r *metricsRepository) resolveHostID(ctx context.Context, nodeName string) string {
	var nodeIP string
	if ipMap, err := r.getIPMap(ctx); err == nil {
		nodeIP = nodeIPByName(ipMap)[nodeName]
	}
	return pickHostID(nodeName, nodeIP, r.activeHostIDs(ctx))
}

// pickHostID 在近期出现过的主机标识里找这个节点：先认节点名，再认节点 IP；都没有时用节点名
// （当前 Collector 的写法）。
func pickHostID(nodeName, nodeIP string, activeIDs []string) string {
	if slices.Contains(activeIDs, nodeName) {
		return nodeName
	}
	if nodeIP != "" && slices.Contains(activeIDs, nodeIP) {
		return nodeIP
	}
	return nodeName
}

// activeHostIDs 近期有数据的主机标识（带缓存）。查询失败时返回 nil，由 pickHostID 按节点名处理。
func (r *metricsRepository) activeHostIDs(ctx context.Context) []string {
	r.hostIDsMu.RLock()
	if r.hostIDs != nil && time.Since(r.hostIDsTime) < hostIDsTTL {
		ids := r.hostIDs
		r.hostIDsMu.RUnlock()
		return ids
	}
	r.hostIDsMu.RUnlock()

	ids, err := r.listActiveHostIDs(ctx)
	if err != nil {
		logger.Warn("近期主机标识查询失败，按节点名查询", "err", err)
		return nil
	}
	r.rememberHostIDs(ids)
	return ids
}

func (r *metricsRepository) rememberHostIDs(ids []string) {
	r.hostIDsMu.Lock()
	r.hostIDs = ids
	r.hostIDsTime = time.Now()
	r.hostIDsMu.Unlock()
}

// nodeIPByName 把 getIPMap 的 IP→节点名 反转为 节点名→IP。
// 指标的 host 标识是主机名（net.host.name），NodeIP 需从 K8s 节点信息反查；
// 直接拿主机名凑数会让前端把同一个主机名显示两遍。
func nodeIPByName(ipToName map[string]string) map[string]string {
	m := make(map[string]string, len(ipToName))
	for ip, name := range ipToName {
		m[name] = ip
	}
	return m
}

// listActiveHostIDs 从 ClickHouse 获取最近有数据的节点的主机标识
func (r *metricsRepository) listActiveHostIDs(ctx context.Context) ([]string, error) {
	return queryActiveHostIDs(ctx, r.client)
}

// queryActiveHostIDs 最近 5 分钟上报过 node_load1 的主机标识（每个节点一个）。
func queryActiveHostIDs(ctx context.Context, client sdk.ClickHouseClient) ([]string, error) {
	query := `
		SELECT DISTINCT ResourceAttributes['net.host.name'] AS ip
		FROM otel_metrics_gauge
		WHERE MetricName = 'node_load1'
		  AND TimeUnix >= now() - INTERVAL 5 MINUTE
	`
	rows, err := client.Query(ctx, query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, rows.Err()
}

// =============================================================================
// 节点指标组装
// =============================================================================

// buildNodeMetrics 组装单节点完整指标
func (r *metricsRepository) buildNodeMetrics(ctx context.Context, ip, nodeName string) (*metrics.NodeMetrics, error) {
	nm := &metrics.NodeMetrics{
		NodeName:  nodeName,
		NodeIP:    ip,
		Timestamp: time.Now(),
	}

	// hwmon chip 可读名只有一张小表，先同步查一次，温度 / 硬件 / 画像三处共用
	chipNameByPath := r.queryChipNames(ctx, ip)
	chipNames := make([]string, 0, len(chipNameByPath))
	for _, name := range chipNameByPath {
		chipNames = append(chipNames, name)
	}
	var machine string // uname machine，Wait 后与 chipNames 一起推导画像

	// 并行查询各指标类别。
	//
	// 每路查询失败必须记账到 Unavailable（2026-08-29 压测缺陷 ①：
	// 此前 8/9 路遇错静默 return，零值被前端当真实测量渲染成 0.0%）。
	// 一路内部只要有查询失败，整个 section 保守地标为不可用 ——
	// 「数据不完整，别信」优于「部分是真的但你分不清哪部分」。
	var wg sync.WaitGroup
	var mu sync.Mutex
	var unavailable []string

	markFailed := func(err error, sections ...string) {
		if err == nil {
			return
		}
		mu.Lock()
		unavailable = append(unavailable, sections...)
		mu.Unlock()
	}

	wg.Add(9) // TCP / System 已并入 fillScalarGauges

	// CPU
	go func() {
		defer wg.Done()
		markFailed(r.fillCPU(ctx, ip, nm), metrics.SectionCPU)
	}()

	// 标量 gauge：内存 / TCP / 系统资源 / OOM / 欠压 / 开机时间
	// 六类合并为一个查询（见 fillScalarGauges 的注释）
	go func() {
		defer wg.Done()
		markFailed(r.fillScalarGauges(ctx, ip, nm),
			metrics.SectionMemory, metrics.SectionTCP, metrics.SectionSystem)
	}()

	// Disk
	go func() {
		defer wg.Done()
		markFailed(r.fillDisks(ctx, ip, nm), metrics.SectionDisks)
	}()

	// Network
	go func() {
		defer wg.Done()
		markFailed(r.fillNetworks(ctx, ip, nm), metrics.SectionNetworks)
	}()

	// Temperature
	go func() {
		defer wg.Done()
		markFailed(r.fillTemperature(ctx, ip, nm, chipNameByPath), metrics.SectionTemperature)
	}()

	// Hardware（风扇 / 散热 / 欠压）
	go func() {
		defer wg.Done()
		markFailed(r.fillHardware(ctx, ip, nm), metrics.SectionHardware)
	}()

	// PSI
	go func() {
		defer wg.Done()
		markFailed(r.fillPSI(ctx, ip, nm), metrics.SectionPSI)
	}()

	// VMStat + Softnet
	go func() {
		defer wg.Done()
		markFailed(r.fillVMStat(ctx, ip, nm), metrics.SectionVMStat)
	}()

	// Uptime + Kernel + machine
	go func() {
		defer wg.Done()
		m, err := r.fillSystemInfo(ctx, ip, nm)
		machine = m
		markFailed(err, metrics.SectionSystemInfo)
	}()

	wg.Wait()

	nm.HardwareProfile = metrics.DetectHardwareProfile(machine, chipNames)
	ensureNodeMetricsSlices(nm)

	// 采集失败显式声明（错误驱动，替代旧的零值启发式 detectMissingParts）。
	// 消费方据此把缺失格渲染为「无数据」而非绿色 0.0%。
	// 排序保证同一失败集合产出确定的列表（并发写入顺序不定）。
	if len(unavailable) > 0 {
		sort.Strings(unavailable)
		nm.Unavailable = unavailable
		logger.Warn("节点指标采集不全",
			"node", nodeName,
			"缺失", strings.Join(unavailable, ","),
			"提示", "多为 ClickHouse 查询被 context 取消，检查 system.query_log 里的 Broken pipe")
	}

	// 部分失败不是致命错误：节点必须带着 Unavailable 返回，
	// 返回 error 会让调用方丢弃整个节点（比缺几格更糟）。
	return nm, nil
}

// detectMissingParts 找出没采到的部件。
//
// 只检测「每个节点都该有」的四项：温度传感器、风扇、盘温这些本来就因机型而异
// （raspi4 没有盘温、desk 没有风扇转速），报出来是噪声不是信号。
//
// 检测结果而不是包装每一处查询错误：零侵入，且更贴近用户实际看到的现象。
// ensureNodeMetricsSlices 把 nil 切片补成空切片。
//
// 前端类型声明的是数组（disks: NodeDisk[]），而 Go 的 nil 切片会序列化成 null 而不是 []，
// 于是 n.disks.find(...) 直接抛 TypeError，整页白屏 ——
// 2026-08-24 线上就是这么崩的：两个节点的 fill* 全部没拿到数据（ClickHouse 查询超时），
// 其余五个节点正常，页面却整个挂掉。
//
// 单个查询失败只该让那一格显示「无数据」，不该炸掉整个页面。
// 这是后端的责任：契约说是数组，就必须给数组。
func ensureNodeMetricsSlices(nm *metrics.NodeMetrics) {
	if nm.Disks == nil {
		nm.Disks = []metrics.NodeDisk{}
	}
	if nm.Networks == nil {
		nm.Networks = []metrics.NodeNetwork{}
	}
	if nm.Temperature.Sensors == nil {
		nm.Temperature.Sensors = []metrics.TempSensor{}
	}
	if nm.CPU.FreqHz == nil {
		nm.CPU.FreqHz = []float64{}
	}
	if nm.Hardware != nil {
		if nm.Hardware.Fans == nil {
			nm.Hardware.Fans = []metrics.FanSensor{}
		}
		if nm.Hardware.Cooling == nil {
			nm.Hardware.Cooling = []metrics.CoolingDevice{}
		}
	}
}

// fillCPU 填充 CPU 指标
func (r *metricsRepository) fillCPU(ctx context.Context, ip string, nm *metrics.NodeMetrics) error {
	skips := newScanSkips("fillCPU")
	defer skips.report()
	// CPU usage from rate of node_cpu_seconds_total
	query := `
		SELECT Attributes['mode'] AS mode, ` + CounterRateExpr + ` AS rate
		FROM otel_metrics_sum
		WHERE MetricName = 'node_cpu_seconds_total'
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL 5 MINUTE
		GROUP BY Attributes['cpu'], mode
		HAVING count() >= 2
	`
	rows, err := r.client.Query(ctx, query, ip)
	if err != nil {
		return err
	}
	defer rows.Close()

	modeRates := make(map[string]float64)
	var totalRate float64
	var coreCount int
	seen := make(map[string]bool)

	for rows.Next() {
		var mode string
		var rate float64
		if err := rows.Scan(&mode, &rate); err != nil {
			skips.add(err)
			continue
		}
		modeRates[mode] += rate
		totalRate += rate
		if !seen[mode] {
			seen[mode] = true
		}
	}

	// Count unique cores from idle mode
	coreQuery := `
		SELECT count(DISTINCT Attributes['cpu'])
		FROM otel_metrics_sum
		WHERE MetricName = 'node_cpu_seconds_total'
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL 5 MINUTE
	`
	r.client.QueryRow(ctx, coreQuery, ip).Scan(&coreCount)

	if totalRate > 0 {
		nm.CPU.UsagePct = roundTo(clamp((1-modeRates["idle"]/totalRate)*100, 0, 100), 2)
		nm.CPU.UserPct = roundTo(safeDivPct(modeRates["user"], totalRate), 2)
		nm.CPU.SystemPct = roundTo(safeDivPct(modeRates["system"], totalRate), 2)
		nm.CPU.IOWaitPct = roundTo(safeDivPct(modeRates["iowait"], totalRate), 2)
	}
	nm.CPU.Cores = coreCount

	// Load averages (gauge)
	loadQuery := `
		SELECT MetricName, argMax(Value, TimeUnix)
		FROM otel_metrics_gauge
		WHERE MetricName IN ('node_load1', 'node_load5', 'node_load15')
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL 2 MINUTE
		GROUP BY MetricName
	`
	loadRows, err := r.client.Query(ctx, loadQuery, ip)
	if err != nil {
		return err
	}
	defer loadRows.Close()

	for loadRows.Next() {
		var name string
		var val float64
		if err := loadRows.Scan(&name, &val); err != nil {
			continue
		}
		switch name {
		case "node_load1":
			nm.CPU.Load1 = roundTo(val, 2)
		case "node_load5":
			nm.CPU.Load5 = roundTo(val, 2)
		case "node_load15":
			nm.CPU.Load15 = roundTo(val, 2)
		}
	}

	// 各核当前频率 + 标称最高频率（cpufreq collector；热降频判定在 Master）
	//
	// 窗口取 5 分钟而非 2 分钟：实测偶发某个节点这一格变成「无数据」，
	// 每次还换一台 —— ClickHouse 瞬时抖动而已，数据本身一直在。
	// argMax 取的仍是最新值，放宽窗口不影响准确性。
	freqRows, err := r.client.Query(ctx, `
		SELECT toUInt32OrZero(Attributes['cpu']) AS cpu,
		       argMaxIf(Value, TimeUnix, MetricName='node_cpu_scaling_frequency_hertz') AS cur,
		       argMaxIf(Value, TimeUnix, MetricName='node_cpu_scaling_frequency_max_hertz') AS maxv
		FROM otel_metrics_gauge
		WHERE MetricName IN ('node_cpu_scaling_frequency_hertz', 'node_cpu_scaling_frequency_max_hertz')
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL 5 MINUTE
		GROUP BY cpu
		ORDER BY cpu
	`, ip)
	if err != nil {
		return err
	}
	defer freqRows.Close()
	for freqRows.Next() {
		var cpu uint32
		var cur, maxv float64
		if err := freqRows.Scan(&cpu, &cur, &maxv); err != nil {
			continue
		}
		nm.CPU.FreqHz = append(nm.CPU.FreqHz, cur)
		if maxv > nm.CPU.FreqMaxHz {
			nm.CPU.FreqMaxHz = maxv
		}
	}
	return nil
}

// fillScalarGauges 一次查回该节点全部「标量 gauge」指标。
//
// 内存 / TCP / 系统资源 / OOM / 欠压 / 开机时间原本是 6 个独立查询，
// 但它们形状完全一样（gauge 表 + argMax + GROUP BY MetricName），
// 唯一差别只是 IN 列表 —— 合成一个查询后每个节点少 5 次往返。
//
// 为什么值得合：实测每节点 27 个查询、7 个节点串行共享一个 30 秒 ctx，
// ClickHouse 单实例平均 440ms/查询，后半段节点的查询会被 context 取消。
// 减少往返次数比调大超时更治本。
// 详见 config 仓 global/incidents/2026-08-24-atlhyper-metrics-blank-page.md
//
// 一并取 count()：欠压位需要用它区分「没有这个传感器」和「传感器读数为 0」。
func (r *metricsRepository) fillScalarGauges(ctx context.Context, ip string, nm *metrics.NodeMetrics) error {
	skips := newScanSkips("fillScalarGauges")
	defer skips.report()
	query := `
		SELECT MetricName, argMax(Value, TimeUnix) AS v, count() AS n
		FROM otel_metrics_gauge
		WHERE MetricName IN (
			'node_memory_MemTotal_bytes', 'node_memory_MemAvailable_bytes',
			'node_memory_MemFree_bytes', 'node_memory_Cached_bytes',
			'node_memory_Buffers_bytes', 'node_memory_SwapTotal_bytes',
			'node_memory_SwapFree_bytes',
			'node_netstat_Tcp_CurrEstab', 'node_sockstat_TCP_alloc',
			'node_sockstat_TCP_inuse', 'node_sockstat_TCP_tw', 'node_sockstat_sockets_used',
			'node_nf_conntrack_entries', 'node_nf_conntrack_entries_limit',
			'node_filefd_allocated', 'node_filefd_maximum', 'node_entropy_available_bits',
			'node_procs_running', 'node_procs_blocked', 'node_arp_entries',
			'node_timex_offset_seconds', 'node_timex_sync_status',
			'node_vmstat_oom_kill', 'node_boot_time_seconds',
			'node_hwmon_in_lcrit_alarm_volts'
		)
		AND ResourceAttributes['net.host.name'] = ?
		AND TimeUnix >= now() - INTERVAL 2 MINUTE
		GROUP BY MetricName
	`
	rows, err := r.client.Query(ctx, query, ip)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var name string
		var val float64
		var cnt uint64
		if err := rows.Scan(&name, &val, &cnt); err != nil {
			skips.add(err)
			continue
		}
		applyScalarGauge(nm, name, val, cnt)
	}

	if nm.Memory.TotalBytes > 0 {
		nm.Memory.UsagePct = roundTo(clamp(
			(1-float64(nm.Memory.AvailableBytes)/float64(nm.Memory.TotalBytes))*100, 0, 100), 2)
	}
	if nm.Memory.SwapTotalBytes > 0 {
		nm.Memory.SwapUsagePct = roundTo(clamp(
			(1-float64(nm.Memory.SwapFreeBytes)/float64(nm.Memory.SwapTotalBytes))*100, 0, 100), 2)
	}
	return nil
}

// applyScalarGauge 把一个标量指标写进对应字段。
// 抽出来是为了能单测这张映射表 —— 合并查询最大的风险就是映射写错。
func applyScalarGauge(nm *metrics.NodeMetrics, name string, val float64, cnt uint64) {
	switch name {
	// ── 内存 ──
	case "node_memory_MemTotal_bytes":
		nm.Memory.TotalBytes = int64(val)
	case "node_memory_MemAvailable_bytes":
		nm.Memory.AvailableBytes = int64(val)
	case "node_memory_MemFree_bytes":
		nm.Memory.FreeBytes = int64(val)
	case "node_memory_Cached_bytes":
		nm.Memory.CachedBytes = int64(val)
	case "node_memory_Buffers_bytes":
		nm.Memory.BuffersBytes = int64(val)
	case "node_memory_SwapTotal_bytes":
		nm.Memory.SwapTotalBytes = int64(val)
	case "node_memory_SwapFree_bytes":
		nm.Memory.SwapFreeBytes = int64(val)

	// ── TCP / socket ──
	case "node_netstat_Tcp_CurrEstab":
		nm.TCP.CurrEstab = int64(val)
	case "node_sockstat_TCP_alloc":
		nm.TCP.Alloc = int64(val)
	case "node_sockstat_TCP_inuse":
		nm.TCP.InUse = int64(val)
	case "node_sockstat_TCP_tw":
		nm.TCP.TimeWait = int64(val)
	case "node_sockstat_sockets_used":
		nm.TCP.SocketsUsed = int64(val)

	// ── 系统资源 ──
	case "node_nf_conntrack_entries":
		nm.System.ConntrackEntries = int64(val)
	case "node_nf_conntrack_entries_limit":
		nm.System.ConntrackLimit = int64(val)
	case "node_filefd_allocated":
		nm.System.FilefdAllocated = int64(val)
	case "node_filefd_maximum":
		// 现代内核 fs.file-max 默认 2^63-1 = 无限制；
		// 透传会让前端渲染出「Max: 9223372036854.8M」这种天文数字
		if val >= 1e15 {
			nm.System.FilefdUnlimited = true
		} else {
			nm.System.FilefdMax = int64(val)
		}
	case "node_entropy_available_bits":
		nm.System.EntropyBits = int64(val)
	case "node_procs_running":
		nm.System.ProcsRunning = int64(val)
	case "node_procs_blocked":
		nm.System.ProcsBlocked = int64(val)
	case "node_arp_entries":
		// 按网卡上报，多网卡时 argMax 只留一条；家庭集群每台只有一块业务网卡
		nm.System.ArpEntries = int64(val)
	case "node_timex_offset_seconds":
		nm.System.TimeOffsetMs = roundTo(val*1000, 3)
	case "node_timex_sync_status":
		nm.System.TimeSynced = val > 0

	// ── 内存错误：用累计值而非速率，一次 OOM 后速率立刻归零，
	//    但「这台机器杀过进程」必须一直看得见 ──
	case "node_vmstat_oom_kill":
		nm.Memory.OOMKillTotal = int64(val)

	// ── 开机时间 ──
	case "node_boot_time_seconds":
		if val > 0 {
			nm.Uptime = time.Now().Unix() - int64(val)
		}

	// ── 欠压（只有树莓派有这个传感器）──
	case "node_hwmon_in_lcrit_alarm_volts":
		if cnt > 0 {
			alarm := val > 0
			if nm.Hardware == nil {
				nm.Hardware = &metrics.NodeHardware{
					Fans:    []metrics.FanSensor{},
					Cooling: []metrics.CoolingDevice{},
				}
			}
			nm.Hardware.UndervoltAlarm = &alarm
		}
	}
}

// fillDisks 填充磁盘指标
func (r *metricsRepository) fillDisks(ctx context.Context, ip string, nm *metrics.NodeMetrics) error {
	skips := newScanSkips("fillDisks")
	defer skips.report()
	// 容量 (gauge)
	query := `
		SELECT Attributes['device'] AS device,
		       Attributes['mountpoint'] AS mp,
		       Attributes['fstype'] AS fs,
		       argMaxIf(Value, TimeUnix, MetricName='node_filesystem_size_bytes') AS total,
		       argMaxIf(Value, TimeUnix, MetricName='node_filesystem_avail_bytes') AS avail,
		       argMaxIf(Value, TimeUnix, MetricName='node_filesystem_files') AS inodes,
		       argMaxIf(Value, TimeUnix, MetricName='node_filesystem_files_free') AS inodesFree,
		       argMaxIf(Value, TimeUnix, MetricName='node_filesystem_readonly') AS readonly
		FROM otel_metrics_gauge
		WHERE MetricName IN (
			'node_filesystem_size_bytes', 'node_filesystem_avail_bytes',
			'node_filesystem_files', 'node_filesystem_files_free', 'node_filesystem_readonly'
		)
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL 2 MINUTE
		  AND Attributes['fstype'] NOT IN ('tmpfs', 'devtmpfs', 'overlay', 'squashfs')
		GROUP BY device, mp, fs
		HAVING total > 0
	`
	rows, err := r.client.Query(ctx, query, ip)
	if err != nil {
		return err
	}
	defer rows.Close()

	// 一块物理盘可能挂多个分区，容量按行保留（用户看的是挂载点），
	// IO 是设备级的，按归一化后的块设备名索引，稍后回填到它的每个分区行
	var fsDisks []*metrics.NodeDisk
	byBlockDev := make(map[string][]*metrics.NodeDisk)
	for rows.Next() {
		var d metrics.NodeDisk
		var total, avail, inodes, inodesFree, readonly float64
		if err := rows.Scan(&d.Device, &d.MountPoint, &d.FSType, &total, &avail, &inodes, &inodesFree, &readonly); err != nil {
			skips.add(err)
			continue
		}
		d.TotalBytes = int64(total)
		d.AvailBytes = int64(avail)
		if total > 0 {
			d.UsagePct = roundTo(clamp((1-avail/total)*100, 0, 100), 2)
		}
		if inodes > 0 {
			d.InodeUsagePct = roundTo(clamp((1-inodesFree/inodes)*100, 0, 100), 2)
		}
		d.ReadOnly = readonly > 0
		fsDisks = append(fsDisks, &d)
		blk := normalizeBlockDevice(d.Device)
		byBlockDev[blk] = append(byBlockDev[blk], &d)
	}

	// IO rates (sum)
	ioQuery := `
		SELECT Attributes['device'] AS device, MetricName, ` + CounterRateExpr + ` AS rate
		FROM otel_metrics_sum
		WHERE MetricName IN (
			'node_disk_read_bytes_total', 'node_disk_written_bytes_total',
			'node_disk_reads_completed_total', 'node_disk_writes_completed_total',
			'node_disk_io_time_seconds_total',
			'node_disk_read_time_seconds_total', 'node_disk_write_time_seconds_total',
			'node_disk_io_time_weighted_seconds_total'
		)
		AND ResourceAttributes['net.host.name'] = ?
		AND TimeUnix >= now() - INTERVAL 5 MINUTE
		GROUP BY device, MetricName
		HAVING count() >= 2
	`
	ioRows, err := r.client.Query(ctx, ioQuery, ip)
	if err != nil {
		return err
	}
	defer ioRows.Close()

	// 块设备级 IO 先攒在这里，最后回填到对应的分区行
	type blockIO struct {
		readBytes, writeBytes, readIOPS, writeIOPS, utilPct, queue float64
		readTime, writeTime                                        float64
	}
	blockIOs := make(map[string]*blockIO)

	for ioRows.Next() {
		var device, metricName string
		var rate float64
		if err := ioRows.Scan(&device, &metricName, &rate); err != nil {
			continue
		}
		if !isWholeBlockDevice(device) {
			continue // 分区级记录已包含在整盘行里
		}
		b, ok := blockIOs[device]
		if !ok {
			b = &blockIO{}
			blockIOs[device] = b
		}
		switch metricName {
		case "node_disk_read_bytes_total":
			b.readBytes = rate
		case "node_disk_written_bytes_total":
			b.writeBytes = rate
		case "node_disk_reads_completed_total":
			b.readIOPS = rate
		case "node_disk_writes_completed_total":
			b.writeIOPS = rate
		case "node_disk_io_time_seconds_total":
			b.utilPct = clamp(rate*100, 0, 100)
		case "node_disk_read_time_seconds_total":
			b.readTime = rate
		case "node_disk_write_time_seconds_total":
			b.writeTime = rate
		case "node_disk_io_time_weighted_seconds_total":
			b.queue = rate
		}
	}

	// 回填：同一块盘的所有分区行共享该盘的 IO 读数
	for dev, b := range blockIOs {
		targets := byBlockDev[dev]
		if len(targets) == 0 {
			// 没有任何文件系统挂在它上面（LVM 的 dm-N、未挂载的盘）——
			// 单独成行，让 IO 至少可见，而不是悄悄丢掉
			d := &metrics.NodeDisk{Device: dev}
			fsDisks = append(fsDisks, d)
			targets = []*metrics.NodeDisk{d}
		}
		for _, d := range targets {
			d.ReadBytesPerSec = roundTo(b.readBytes, 2)
			d.WriteBytesPerSec = roundTo(b.writeBytes, 2)
			d.ReadIOPS = roundTo(b.readIOPS, 2)
			d.WriteIOPS = roundTo(b.writeIOPS, 2)
			d.IOUtilPct = roundTo(b.utilPct, 2)
			d.QueueDepth = roundTo(b.queue, 2)
			d.AwaitReadMs = awaitMs(b.readTime, b.readIOPS)
			d.AwaitWriteMs = awaitMs(b.writeTime, b.writeIOPS)
		}
	}

	for _, d := range fsDisks {
		nm.Disks = append(nm.Disks, *d)
	}
	return nil
}

// fillNetworks 填充网络指标
func (r *metricsRepository) fillNetworks(ctx context.Context, ip string, nm *metrics.NodeMetrics) error {
	skips := newScanSkips("fillNetworks")
	defer skips.report()
	// 网络状态 (gauge)
	query := `
		SELECT Attributes['device'] AS iface,
		       argMaxIf(Value, TimeUnix, MetricName='node_network_up') AS up,
		       argMaxIf(Value, TimeUnix, MetricName='node_network_speed_bytes') AS speed,
		       argMaxIf(Value, TimeUnix, MetricName='node_network_mtu_bytes') AS mtu
		FROM otel_metrics_gauge
		WHERE MetricName IN ('node_network_up', 'node_network_speed_bytes', 'node_network_mtu_bytes')
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL 2 MINUTE
		GROUP BY iface
	`
	rows, err := r.client.Query(ctx, query, ip)
	if err != nil {
		return err
	}
	defer rows.Close()

	ifMap := make(map[string]*metrics.NodeNetwork)
	for rows.Next() {
		var n metrics.NodeNetwork
		var up, speed, mtu float64
		if err := rows.Scan(&n.Interface, &up, &speed, &mtu); err != nil {
			skips.add(err)
			continue
		}
		n.Up = up > 0
		n.SpeedBps = int64(speed)
		n.MTU = int(mtu)
		ifMap[n.Interface] = &n
	}

	// 网络吞吐 (rate from sum)
	rateQuery := `
		SELECT Attributes['device'] AS iface, MetricName, ` + CounterRateExpr + ` AS rate
		FROM otel_metrics_sum
		WHERE MetricName IN (
			'node_network_receive_bytes_total', 'node_network_transmit_bytes_total',
			'node_network_receive_packets_total', 'node_network_transmit_packets_total',
			'node_network_receive_errs_total', 'node_network_transmit_errs_total',
			'node_network_receive_drop_total', 'node_network_transmit_drop_total'
		)
		AND ResourceAttributes['net.host.name'] = ?
		AND TimeUnix >= now() - INTERVAL 5 MINUTE
		GROUP BY iface, MetricName
		HAVING count() >= 2
	`
	rateRows, err := r.client.Query(ctx, rateQuery, ip)
	if err != nil {
		return err
	}
	defer rateRows.Close()

	for rateRows.Next() {
		var iface, metricName string
		var rate float64
		if err := rateRows.Scan(&iface, &metricName, &rate); err != nil {
			continue
		}
		n, ok := ifMap[iface]
		if !ok {
			n = &metrics.NodeNetwork{Interface: iface}
			ifMap[iface] = n
		}
		switch metricName {
		case "node_network_receive_bytes_total":
			n.RxBytesPerSec = roundTo(rate, 2)
		case "node_network_transmit_bytes_total":
			n.TxBytesPerSec = roundTo(rate, 2)
		case "node_network_receive_packets_total":
			n.RxPktPerSec = roundTo(rate, 2)
		case "node_network_transmit_packets_total":
			n.TxPktPerSec = roundTo(rate, 2)
		case "node_network_receive_errs_total":
			n.RxErrPerSec = roundTo(rate, 2)
		case "node_network_transmit_errs_total":
			n.TxErrPerSec = roundTo(rate, 2)
		case "node_network_receive_drop_total":
			n.RxDropPerSec = roundTo(rate, 2)
		case "node_network_transmit_drop_total":
			n.TxDropPerSec = roundTo(rate, 2)
		}
	}

	for _, n := range ifMap {
		nm.Networks = append(nm.Networks, *n)
	}
	return nil
}

// fillTemperature 填充温度指标：所有 hwmon 传感器 + 可读 chip 名。
// CPU 温度 / 阈值取 CPU 类传感器（coretemp / SoC thermal zone）里最热的一个，
// 不再取 Sensors[0]（那取决于 ClickHouse 的返回顺序，NVMe 排前面就会把盘温当 CPU 温）。
func (r *metricsRepository) fillTemperature(ctx context.Context, ip string, nm *metrics.NodeMetrics, chipNameByPath map[string]string) error {
	skips := newScanSkips("fillTemperature")
	defer skips.report()
	query := `
		SELECT Attributes['chip'] AS chip, Attributes['sensor'] AS sensor,
		       argMaxIf(Value, TimeUnix, MetricName='node_hwmon_temp_celsius') AS current,
		       argMaxIf(Value, TimeUnix, MetricName='node_hwmon_temp_max_celsius') AS maxv,
		       argMaxIf(Value, TimeUnix, MetricName='node_hwmon_temp_crit_celsius') AS crit
		FROM otel_metrics_gauge
		WHERE MetricName IN ('node_hwmon_temp_celsius', 'node_hwmon_temp_max_celsius', 'node_hwmon_temp_crit_celsius')
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL 2 MINUTE
		GROUP BY chip, sensor
		ORDER BY chip, sensor
	`
	rows, err := r.client.Query(ctx, query, ip)
	if err != nil {
		return err
	}
	defer rows.Close()

	var hottestCPU *metrics.TempSensor
	for rows.Next() {
		var s metrics.TempSensor
		if err := rows.Scan(&s.Chip, &s.Sensor, &s.CurrentC, &s.MaxC, &s.CritC); err != nil {
			skips.add(err)
			continue
		}
		s.ChipName = chipNameByPath[s.Chip]
		s.CurrentC = roundTo(s.CurrentC, 2)
		s.MaxC = sanitizeTempLimit(s.MaxC)
		s.CritC = sanitizeTempLimit(s.CritC)
		nm.Temperature.Sensors = append(nm.Temperature.Sensors, s)
		if s.Class() == metrics.TempClassCPU && (hottestCPU == nil || s.CurrentC > hottestCPU.CurrentC) {
			last := nm.Temperature.Sensors[len(nm.Temperature.Sensors)-1]
			hottestCPU = &last
		}
	}
	if hottestCPU != nil {
		nm.Temperature.CPUTempC = roundTo(hottestCPU.CurrentC, 1)
		nm.Temperature.CPUMaxC = hottestCPU.MaxC
		nm.Temperature.CPUCritC = hottestCPU.CritC
	}
	return nil
}

// queryChipNames 取 hwmon chip 路径 → 可读名（node_hwmon_chip_names 的 chip / chip_name 标签）。
// 查不到返回空 map，调用方按「无可读名」降级，不报错。
func (r *metricsRepository) queryChipNames(ctx context.Context, ip string) map[string]string {
	names := make(map[string]string)
	rows, err := r.client.Query(ctx, `
		SELECT DISTINCT Attributes['chip'], Attributes['chip_name']
		FROM otel_metrics_gauge
		WHERE MetricName = 'node_hwmon_chip_names'
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL 2 MINUTE
	`, ip)
	if err != nil {
		return names
	}
	defer rows.Close()
	for rows.Next() {
		var chip, name string
		if err := rows.Scan(&chip, &name); err == nil && chip != "" {
			names[chip] = name
		}
	}
	return names
}

// fillHardware 填充风扇 / 散热设备 / 欠压告警。
// 任一传感器不存在时对应切片为空 / 指针为 nil，Master 据此显示「无数据」。
func (r *metricsRepository) fillHardware(ctx context.Context, ip string, nm *metrics.NodeMetrics) error {
	hw := &metrics.NodeHardware{Fans: []metrics.FanSensor{}, Cooling: []metrics.CoolingDevice{}}

	fanRows, err := r.client.Query(ctx, `
		SELECT Attributes['chip'], Attributes['sensor'], argMax(Value, TimeUnix)
		FROM otel_metrics_gauge
		WHERE MetricName = 'node_hwmon_fan_rpm'
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL 2 MINUTE
		GROUP BY Attributes['chip'], Attributes['sensor']
	`, ip)
	if err == nil {
		for fanRows.Next() {
			var f metrics.FanSensor
			if err := fanRows.Scan(&f.Chip, &f.Sensor, &f.RPM); err == nil {
				hw.Fans = append(hw.Fans, f)
			}
		}
		fanRows.Close()
	}

	coolRows, err := r.client.Query(ctx, `
		SELECT Attributes['name'] AS name, Attributes['type'] AS type,
		       argMaxIf(Value, TimeUnix, MetricName='node_cooling_device_cur_state') AS cur,
		       argMaxIf(Value, TimeUnix, MetricName='node_cooling_device_max_state') AS maxv
		FROM otel_metrics_gauge
		WHERE MetricName IN ('node_cooling_device_cur_state', 'node_cooling_device_max_state')
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL 2 MINUTE
		GROUP BY name, type
		ORDER BY type, name
	`, ip)
	if err == nil {
		for coolRows.Next() {
			var c metrics.CoolingDevice
			var cur, maxv float64
			if err := coolRows.Scan(&c.Name, &c.Type, &cur, &maxv); err == nil {
				c.CurState, c.MaxState = int(cur), int(maxv)
				hw.Cooling = append(hw.Cooling, c)
			}
		}
		coolRows.Close()
	}

	nm.Hardware = hw
	return nil
}

// 块设备的分区命名有两套规则，不能用一条正则概括：
//   - 基名以数字结尾的（nvme0n1、mmcblk0）用 "p<N>" 分隔：nvme0n1p2
//   - 基名以字母结尾的（sda、vdb）直接接数字：sda2
//
// 用一条 `.*?[a-z]` 之类的松正则会把 nvme0n1 自己切成 nvme0n + 1。
var (
	pPartition = regexp.MustCompile(`^(.+\d)p\d+$`)
	// 只对 sd/hd/vd/xvd 这几族用「字母基名 + 数字」的分区规则。
	// 不能用通用的 ^([a-z]+)\d+$ —— mmcblk0 是整盘不是分区，那条规则会把它切成 mmcblk。
	sdaPartition = regexp.MustCompile(`^((?:x?vd|sd|hd)[a-z]+)\d+$`)
)

// normalizeBlockDevice 把文件系统的设备名归一到 diskstats 用的块设备名。
//
// 两边命名不一致（filesystem: /dev/nvme0n1p2，diskstats: nvme0n1），
// 不归一化就会让同一块盘裂成「有容量无 IO」和「有 IO 无容量」两行。
//
// LVM 例外：/dev/mapper/xxx 在 diskstats 里叫 dm-N，无法从名字推导，保持原样
// —— 那种情况下根分区拿不到 IO，但至少不会张冠李戴。
func normalizeBlockDevice(dev string) string {
	dev = strings.TrimPrefix(dev, "/dev/")
	if dev == "" || strings.HasPrefix(dev, "mapper/") || strings.HasPrefix(dev, "dm-") {
		return dev
	}
	if m := pPartition.FindStringSubmatch(dev); m != nil {
		return m[1]
	}
	if m := sdaPartition.FindStringSubmatch(dev); m != nil {
		return m[1]
	}
	return dev
}

// isWholeBlockDevice 判断是否整盘（而非分区）。
// /proc/diskstats 会同时给出 mmcblk0 与 mmcblk0p1/p2 三行，
// 分区行的读写已经计入整盘行，两者都取会让同一块盘的 IO 重复出现。
func isWholeBlockDevice(dev string) bool {
	return normalizeBlockDevice(dev) == dev
}

// tempLimitCeilingC 超过它的温度阈值视为传感器垃圾值（实测 NVMe temp2 上报 max=65261.85）
const tempLimitCeilingC = 200

// sanitizeTempLimit 把物理上不可能的阈值归零，交给 Master 按画像兜底
func sanitizeTempLimit(v float64) float64 {
	if v <= 0 || v > tempLimitCeilingC {
		return 0
	}
	return v
}

// awaitMs 平均 IO 延迟（毫秒）= 累计耗时速率 ÷ 完成次数速率
func awaitMs(timeRate, opsRate float64) float64 {
	if opsRate <= 0 {
		return 0
	}
	return roundTo(timeRate/opsRate*1000, 2)
}

// fillPSI 填充 Pressure Stall Info
func (r *metricsRepository) fillPSI(ctx context.Context, ip string, nm *metrics.NodeMetrics) error {
	skips := newScanSkips("fillPSI")
	defer skips.report()
	query := `
		SELECT MetricName, ` + CounterRateExpr + ` AS rate
		FROM otel_metrics_sum
		WHERE MetricName IN (
			'node_pressure_cpu_waiting_seconds_total',
			'node_pressure_memory_waiting_seconds_total',
			'node_pressure_memory_stalled_seconds_total',
			'node_pressure_io_waiting_seconds_total',
			'node_pressure_io_stalled_seconds_total'
		)
		AND ResourceAttributes['net.host.name'] = ?
		AND TimeUnix >= now() - INTERVAL 5 MINUTE
		GROUP BY MetricName
		HAVING count() >= 2
	`
	rows, err := r.client.Query(ctx, query, ip)
	if err != nil {
		return err
	}
	defer rows.Close()

	for rows.Next() {
		var name string
		var rate float64
		if err := rows.Scan(&name, &rate); err != nil {
			skips.add(err)
			continue
		}
		pct := roundTo(clamp(rate*100, 0, 100), 2)
		switch name {
		case "node_pressure_cpu_waiting_seconds_total":
			nm.PSI.CPUSomePct = pct
		case "node_pressure_memory_waiting_seconds_total":
			nm.PSI.MemSomePct = pct
		case "node_pressure_memory_stalled_seconds_total":
			nm.PSI.MemFullPct = pct
		case "node_pressure_io_waiting_seconds_total":
			nm.PSI.IOSomePct = pct
		case "node_pressure_io_stalled_seconds_total":
			nm.PSI.IOFullPct = pct
		}
	}
	return nil
}

// fillVMStat 填充 VMStat + Softnet
// vmstat 指标在 gauge 表（OTel collector 将其归类为 gauge），softnet 在 sum 表
func (r *metricsRepository) fillVMStat(ctx context.Context, ip string, nm *metrics.NodeMetrics) error {
	skips := newScanSkips("fillVMStat")
	defer skips.report()
	rateQuery := `
		SELECT MetricName, ` + CounterRateExpr + ` AS rate
		FROM %s
		WHERE MetricName IN (%s)
		AND ResourceAttributes['net.host.name'] = ?
		AND TimeUnix >= now() - INTERVAL 5 MINUTE
		GROUP BY MetricName
		HAVING count() >= 2
	`

	// vmstat: gauge 表
	vmstatQuery := fmt.Sprintf(rateQuery, "otel_metrics_gauge",
		"'node_vmstat_pgfault', 'node_vmstat_pgmajfault', 'node_vmstat_pswpin', 'node_vmstat_pswpout'")
	// softnet: sum 表
	softnetQuery := fmt.Sprintf(rateQuery, "otel_metrics_sum",
		"'node_softnet_dropped_total', 'node_softnet_times_squeezed_total'")

	var firstErr error
	for _, q := range []string{vmstatQuery, softnetQuery} {
		rows, err := r.client.Query(ctx, q, ip)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for rows.Next() {
			var name string
			var rate float64
			if err := rows.Scan(&name, &rate); err != nil {
				skips.add(err)
				continue
			}
			switch name {
			case "node_vmstat_pgfault":
				nm.VMStat.PgFaultPerSec = roundTo(rate, 2)
			case "node_vmstat_pgmajfault":
				nm.VMStat.PgMajFaultPerSec = roundTo(rate, 2)
			case "node_vmstat_pswpin":
				nm.VMStat.PswpInPerSec = roundTo(rate, 2)
			case "node_vmstat_pswpout":
				nm.VMStat.PswpOutPerSec = roundTo(rate, 2)
			case "node_softnet_dropped_total":
				nm.Softnet.DroppedPerSec = roundTo(rate, 2)
			case "node_softnet_times_squeezed_total":
				nm.Softnet.SqueezedPerSec = roundTo(rate, 2)
			}
		}
		rows.Close()
	}

	return firstErr
}

// unameQuery 取某节点最近一条 uname 标签。
//
// ⚠️ 必须带时间窗：ORDER BY TimeUnix DESC LIMIT 1 用不上主键（TimeUnix 排在 Map 列之后），
// 没有时间条件就扫全部 7 天分区 —— 2026-09-11 实测单次 128,789 行 / 45 MiB，
// 每 30s × 每节点 × 每 agent，是全库扫描量第一名；加 15 分钟窗后 7,349 行 / 1.19 MiB。
// uname 每 15s 上报一次，15 分钟内必有值；超过 15 分钟没上报时其他指标早已 Unavailable。
const unameQuery = `
		SELECT Attributes['release'], Attributes['machine']
		FROM otel_metrics_gauge
		WHERE MetricName = 'node_uname_info'
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL 15 MINUTE
		ORDER BY TimeUnix DESC LIMIT 1
	`

// fillSystemInfo 填充 Kernel，并返回 uname machine（x86_64 / aarch64，画像识别用）。
// Uptime 由 fillScalarGauges 从 node_boot_time_seconds 换算。
func (r *metricsRepository) fillSystemInfo(ctx context.Context, ip string, nm *metrics.NodeMetrics) (string, error) {
	// Kernel + machine from uname info labels。
	// 开机时间已并入 fillScalarGauges，这里只剩 uname。
	var kernel, machine string
	err := r.client.QueryRow(ctx, unameQuery, ip).Scan(&kernel, &machine)
	if err == nil {
		nm.Kernel = kernel
	}

	return machine, nil
}

// =============================================================================
// 时序查询
// =============================================================================

// queryGaugeSeries gauge 指标时序查询
func (r *metricsRepository) queryGaugeSeries(ctx context.Context, ip, metric string, since int64) ([]metrics.Point, error) {
	query := fmt.Sprintf(`
		SELECT toStartOfInterval(TimeUnix, INTERVAL 60 SECOND) AS ts,
		       avg(Value) AS val
		FROM otel_metrics_gauge
		WHERE MetricName = ?
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL %d SECOND
		GROUP BY ts
		ORDER BY ts
	`, since)

	rows, err := r.client.Query(ctx, query, metric, ip)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var points []metrics.Point
	for rows.Next() {
		var p metrics.Point
		if err := rows.Scan(&p.Timestamp, &p.Value); err != nil {
			return nil, err
		}
		points = append(points, p)
	}
	if points == nil {
		points = []metrics.Point{}
	}
	return points, rows.Err()
}

// queryCounterSeries counter 指标时序查询（Go 侧计算 rate）
func (r *metricsRepository) queryCounterSeries(ctx context.Context, ip, metric string, since int64) ([]metrics.Point, error) {
	query := fmt.Sprintf(`
		SELECT TimeUnix, Value
		FROM otel_metrics_sum
		WHERE MetricName = ?
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL %d SECOND
		ORDER BY TimeUnix
	`, since)

	rows, err := r.client.Query(ctx, query, metric, ip)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var raw []rawPoint
	for rows.Next() {
		var p rawPoint
		if err := rows.Scan(&p.Time, &p.Value); err != nil {
			return nil, err
		}
		raw = append(raw, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	result := computeRateSeries(raw)
	if result == nil {
		result = []metrics.Point{}
	}
	return result, nil
}

// isCounterMetric 判断是否 counter 类型指标
func isCounterMetric(metric string) bool {
	counterMetrics := map[string]bool{
		"node_cpu_seconds_total":            true,
		"node_disk_read_bytes_total":        true,
		"node_disk_written_bytes_total":     true,
		"node_disk_reads_completed_total":   true,
		"node_disk_writes_completed_total":  true,
		"node_disk_io_time_seconds_total":   true,
		"node_network_receive_bytes_total":  true,
		"node_network_transmit_bytes_total": true,
		"node_softnet_dropped_total":        true,
		"node_softnet_times_squeezed_total": true,
	}
	return counterMetrics[metric]
}

// GetNodeMetricsHistory 获取节点历史时序（按指标分组: cpu/memory/disk/temp/memPressure/diskIO/network，与 1 小时内的预聚合同一组；
// 另有 tempMax：温度每格里的最高值，与 temp（每格的平均）同一条查询）
//
// 时间粒度自动调整:
//   - ≤6h  → 1min  (最多 360 点)
//   - ≤24h → 5min  (最多 288 点)
//   - >24h → 15min
//
// 四个指标全部查询失败时返回错误（调用方据此显示「加载失败」而不是「暂无数据」）；
// 部分失败时返回其余指标并记告警。
func (r *metricsRepository) GetNodeMetricsHistory(ctx context.Context, nodeName string, since time.Duration) (map[string][]metrics.Point, error) {
	hostID := r.resolveHostID(ctx, nodeName)
	sec := sinceSeconds(since)

	// 自动调整采样粒度
	intervalSec := 60 // 默认 1 分钟
	if since > 24*time.Hour {
		intervalSec = 900 // 15 分钟
	} else if since > 6*time.Hour {
		intervalSec = 300 // 5 分钟
	}

	historyQueries := []struct {
		key string
		run func(ctx context.Context, hostID string, sinceSec int64, intervalSec int) ([]metrics.Point, error)
	}{
		{"cpu", r.queryCPUHistory},
		{"memory", r.queryMemoryHistory},
		{"disk", r.queryDiskHistory},
		{"temp", r.queryTempHistory}, // 同时带出 tempMax
		{"memPressure", r.queryMemPressureHistory},
		{"diskIO", r.queryDiskIOHistory},
		{"network", r.queryNetworkHistory},
	}

	// 并行查询 4 个指标
	type outcome struct {
		key    string
		points []metrics.Point
		peak   []metrics.Point // 只有温度有：每格里的最高值
		err    error
	}
	ch := make(chan outcome, len(historyQueries))
	var wg sync.WaitGroup
	for _, q := range historyQueries {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if q.key == "temp" {
				avg, peak, err := r.queryTempSeries(ctx, hostID, sec, intervalSec)
				ch <- outcome{key: q.key, points: avg, peak: peak, err: err}
				return
			}
			pts, err := q.run(ctx, hostID, sec, intervalSec)
			ch <- outcome{key: q.key, points: pts, err: err}
		}()
	}
	wg.Wait()
	close(ch)

	result := make(map[string][]metrics.Point, len(historyQueries))
	for _, q := range historyQueries {
		result[q.key] = []metrics.Point{}
	}
	result["tempMax"] = []metrics.Point{}
	var failed []string
	var errs []error
	for item := range ch {
		if item.err != nil {
			failed = append(failed, item.key)
			errs = append(errs, fmt.Errorf("%s: %w", item.key, item.err))
			continue
		}
		if item.points != nil {
			result[item.key] = item.points
		}
		if item.peak != nil {
			result["tempMax"] = item.peak
		}
	}
	if len(failed) == len(historyQueries) {
		return nil, fmt.Errorf("节点 %s 的历史查询全部失败: %w", nodeName, errors.Join(errs...))
	}
	if len(failed) > 0 {
		sort.Strings(failed)
		logger.Warn("节点历史查询部分失败，这几项曲线为空", "node", nodeName, "hostID", hostID,
			"失败", strings.Join(failed, ","), "err", errors.Join(errs...))
	}
	return result, nil
}

// queryCPUHistory 查询 CPU 使用率历史
//
// CPU 是 counter 类型 (node_cpu_seconds_total)，按 mode 分组后计算:
//
//	cpu_usage_pct = (1 - idle_delta / total_delta) * 100
func (r *metricsRepository) queryCPUHistory(ctx context.Context, ip string, sinceSec int64, intervalSec int) ([]metrics.Point, error) {
	skips := newScanSkips("queryCPUHistory")
	defer skips.report()
	query := fmt.Sprintf(`
		SELECT ts, 1 - sumIf(delta, mode = 'idle') / sum(delta) AS cpu_pct
		FROM (
			SELECT Attributes['mode'] AS mode,
			       toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS ts,
			       max(Value) - min(Value) AS delta
			FROM otel_metrics_sum
			WHERE MetricName = 'node_cpu_seconds_total'
			  AND ResourceAttributes['net.host.name'] = ?
			  AND TimeUnix >= now() - INTERVAL %d SECOND
			GROUP BY mode, Attributes['cpu'], ts
			HAVING delta > 0
		)
		GROUP BY ts
		HAVING sum(delta) > 0
		ORDER BY ts
	`, intervalSec, sinceSec)

	rows, err := r.client.Query(ctx, query, ip)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var points []metrics.Point
	for rows.Next() {
		var p metrics.Point
		if err := rows.Scan(&p.Timestamp, &p.Value); err != nil {
			skips.add(err)
			continue
		}
		p.Value = roundTo(clamp(p.Value*100, 0, 100), 2)
		points = append(points, p)
	}
	if points == nil {
		points = []metrics.Point{}
	}
	return points, rows.Err()
}

// queryMemoryHistory 查询内存使用率历史
//
// Gauge 类型: usage = (1 - available / total) * 100
func (r *metricsRepository) queryMemoryHistory(ctx context.Context, ip string, sinceSec int64, intervalSec int) ([]metrics.Point, error) {
	skips := newScanSkips("queryMemoryHistory")
	defer skips.report()
	query := fmt.Sprintf(`
		SELECT toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS ts,
		       (1 - avgIf(Value, MetricName = 'node_memory_MemAvailable_bytes') /
		            avgIf(Value, MetricName = 'node_memory_MemTotal_bytes')) * 100 AS mem_pct
		FROM otel_metrics_gauge
		WHERE MetricName IN ('node_memory_MemTotal_bytes', 'node_memory_MemAvailable_bytes')
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL %d SECOND
		GROUP BY ts
		HAVING avgIf(Value, MetricName = 'node_memory_MemTotal_bytes') > 0
		ORDER BY ts
	`, intervalSec, sinceSec)

	rows, err := r.client.Query(ctx, query, ip)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var points []metrics.Point
	for rows.Next() {
		var p metrics.Point
		if err := rows.Scan(&p.Timestamp, &p.Value); err != nil {
			skips.add(err)
			continue
		}
		p.Value = roundTo(clamp(p.Value, 0, 100), 2)
		points = append(points, p)
	}
	if points == nil {
		points = []metrics.Point{}
	}
	return points, rows.Err()
}

// queryDiskHistory 查询磁盘使用率历史（根分区 /）
//
// Gauge 类型: usage = (1 - avail / total) * 100
func (r *metricsRepository) queryDiskHistory(ctx context.Context, ip string, sinceSec int64, intervalSec int) ([]metrics.Point, error) {
	skips := newScanSkips("queryDiskHistory")
	defer skips.report()
	query := fmt.Sprintf(`
		SELECT toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS ts,
		       (1 - avgIf(Value, MetricName = 'node_filesystem_avail_bytes') /
		            avgIf(Value, MetricName = 'node_filesystem_size_bytes')) * 100 AS disk_pct
		FROM otel_metrics_gauge
		WHERE MetricName IN ('node_filesystem_size_bytes', 'node_filesystem_avail_bytes')
		  AND ResourceAttributes['net.host.name'] = ?
		  AND Attributes['mountpoint'] = '/'
		  AND TimeUnix >= now() - INTERVAL %d SECOND
		GROUP BY ts
		HAVING avgIf(Value, MetricName = 'node_filesystem_size_bytes') > 0
		ORDER BY ts
	`, intervalSec, sinceSec)

	rows, err := r.client.Query(ctx, query, ip)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var points []metrics.Point
	for rows.Next() {
		var p metrics.Point
		if err := rows.Scan(&p.Timestamp, &p.Value); err != nil {
			skips.add(err)
			continue
		}
		p.Value = roundTo(clamp(p.Value, 0, 100), 2)
		points = append(points, p)
	}
	if points == nil {
		points = []metrics.Point{}
	}
	return points, rows.Err()
}

// queryTempHistory 查询 CPU 温度历史（每格的平均；最高值见 queryTempSeries）
func (r *metricsRepository) queryTempHistory(ctx context.Context, ip string, sinceSec int64, intervalSec int) ([]metrics.Point, error) {
	avg, _, err := r.queryTempSeries(ctx, ip, sinceSec, intervalSec)
	return avg, err
}

// queryTempSeries CPU 温度历史：每格的平均与每格里的最高值（同一条查询）
func (r *metricsRepository) queryTempSeries(ctx context.Context, ip string, sinceSec int64, intervalSec int) (avg, peak []metrics.Point, err error) {
	skips := newScanSkips("queryTempHistory")
	defer skips.report()
	// 按 chip 分开取每格的平均值（与其余曲线一样按格平均：CPU 温度几秒内就能冲高十几度，按格取最大值会比节点表的读数一直高一截），
	// 在这里按 CPU 类筛（chip 的可读名来自 node_hwmon_chip_names）、取最热的一个：
	// 与节点表、快照的 CPUTempC 同一个口径，不把主板、硬盘等传感器算成 CPU 温度；
	// 同时取每格里的最高值（短时冲高在平均里会被抹平，另画一条）
	query := fmt.Sprintf(`
		SELECT toStartOfInterval(TimeUnix, INTERVAL %d SECOND) AS ts,
		       Attributes['chip'] AS chip,
		       avg(Value) AS temp_c,
		       max(Value) AS temp_max
		FROM otel_metrics_gauge
		WHERE MetricName = 'node_hwmon_temp_celsius'
		  AND ResourceAttributes['net.host.name'] = ?
		  AND TimeUnix >= now() - INTERVAL %d SECOND
		GROUP BY ts, chip
		ORDER BY ts, chip
	`, intervalSec, sinceSec)

	rows, err := r.client.Query(ctx, query, ip)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()

	var temps []tempRow
	for rows.Next() {
		var row tempRow
		if err := rows.Scan(&row.ts, &row.chip, &row.value, &row.peak); err != nil {
			skips.add(err)
			continue
		}
		temps = append(temps, row)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, err
	}
	avg, peak = cpuTempSeries(temps, r.queryChipNames(ctx, ip))
	return avg, peak, nil
}

// tempRow 温度曲线一格里一个 chip 的平均值与最高值
type tempRow struct {
	ts    time.Time
	chip  string
	value float64
	peak  float64
}

// cpuTempSeries 每格取 CPU 类传感器（metrics.TempSensor.Class，与 fillTemperature 的 CPUTempC 同一个分类）里最热的一个：
// 平均取各传感器平均里最高的，最高取各传感器最高值里最高的；没有 CPU 类传感器的格不出点。rows 须按时间排好
func cpuTempSeries(rows []tempRow, chipNames map[string]string) (avg, peak []metrics.Point) {
	avg, peak = []metrics.Point{}, []metrics.Point{}
	for _, row := range rows {
		s := metrics.TempSensor{Chip: row.chip, ChipName: chipNames[row.chip]}
		if s.Class() != metrics.TempClassCPU {
			continue
		}
		v, p := roundTo(row.value, 1), roundTo(row.peak, 1)
		if n := len(avg); n > 0 && avg[n-1].Timestamp.Equal(row.ts) {
			avg[n-1].Value = max(avg[n-1].Value, v)
			peak[n-1].Value = max(peak[n-1].Value, p)
			continue
		}
		avg = append(avg, metrics.Point{Timestamp: row.ts, Value: v})
		peak = append(peak, metrics.Point{Timestamp: row.ts, Value: p})
	}
	return avg, peak
}

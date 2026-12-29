package metrics

import "strings"

// 磁盘刷写的两个指标：内核太旧（5.5 之前）时没有
const (
	MetricDiskFlushes      = "node_disk_flush_requests_total"
	MetricDiskFlushSeconds = "node_disk_flush_requests_time_seconds_total"
)

// 抓 node-exporter 时丢掉的序列，写成「指标名;device 标签」的正则
const (
	// NodeExporterContainerNICs 容器的虚拟网卡：每个 Pod、容器一块，数量跟着它们涨，机器的网络只看物理网卡
	NodeExporterContainerNICs = "node_network_.*;(lxc.*|cilium_.*|veth.*|docker.*|flannel.*|cali.*|tunl.*|vxlan.*|lo)"
	// NodeExporterEmptyDisks nbd 是空设备：内核模块一加载就是 16 个，每个都有全套磁盘指标
	NodeExporterEmptyDisks = "node_disk_.*;nbd[0-9]+"
)

// NodeExporterMetrics 按 node-exporter collector 分组。顺序仅为阅读方便，无语义。
var NodeExporterMetrics = []string{
	// ── cpu / loadavg ──
	"node_cpu_seconds_total",
	"node_load1",
	"node_load5",
	"node_load15",

	// ── meminfo ──
	"node_memory_MemTotal_bytes",
	"node_memory_MemAvailable_bytes",
	"node_memory_MemFree_bytes",
	"node_memory_Cached_bytes",
	"node_memory_Buffers_bytes",
	"node_memory_SwapTotal_bytes",
	"node_memory_SwapFree_bytes",

	// ── diskstats / filesystem ──
	"node_disk_read_bytes_total",
	"node_disk_written_bytes_total",
	"node_disk_reads_completed_total",
	"node_disk_writes_completed_total",
	"node_disk_io_time_seconds_total",
	"node_disk_read_time_seconds_total",        // ÷ reads_completed = 平均读延迟
	"node_disk_write_time_seconds_total",       // ÷ writes_completed = 平均写延迟
	"node_disk_io_time_weighted_seconds_total", // 速率 = 平均队列深度
	MetricDiskFlushes,                          // 刷写次数
	MetricDiskFlushSeconds,                     // ÷ 刷写次数 = 平均刷写耗时
	"node_filesystem_size_bytes",
	"node_filesystem_avail_bytes",
	"node_filesystem_files",      // inode 总数
	"node_filesystem_files_free", // inode 剩余
	"node_filesystem_readonly",   // 1 = 内核已把该文件系统改判只读

	// ── netdev / netclass ──
	"node_network_up",
	"node_network_carrier_changes_total", // 断开、连回各加 1，开机清零：增量 = 断过几次（nic_carrier.go）
	"node_network_speed_bytes",
	"node_network_mtu_bytes",
	"node_network_receive_bytes_total",
	"node_network_transmit_bytes_total",
	"node_network_receive_packets_total",
	"node_network_transmit_packets_total",
	"node_network_receive_errs_total",
	"node_network_transmit_errs_total",
	"node_network_receive_drop_total",
	"node_network_transmit_drop_total",

	// ── hwmon（温度 / 风扇 / 电压）+ thermal cooling device ──
	"node_hwmon_chip_names", // chip 路径 → 可读名（coretemp / nvme / rp1_adc / rpi_volt / pwmfan）
	"node_hwmon_temp_celsius",
	"node_hwmon_temp_max_celsius",
	"node_hwmon_temp_crit_celsius",
	"node_hwmon_fan_rpm",
	"node_hwmon_in_lcrit_alarm_volts", // 树莓派欠压告警位
	"node_cooling_device_cur_state",
	"node_cooling_device_max_state",

	// ── cpufreq（热降频判定）──
	"node_cpu_scaling_frequency_hertz",
	"node_cpu_scaling_frequency_max_hertz",

	// ── pressure (PSI) ──
	"node_pressure_cpu_waiting_seconds_total",
	"node_pressure_memory_waiting_seconds_total",
	"node_pressure_memory_stalled_seconds_total",
	"node_pressure_io_waiting_seconds_total",
	"node_pressure_io_stalled_seconds_total",

	// ── netstat / sockstat / softnet ──
	"node_netstat_Tcp_CurrEstab",
	"node_sockstat_sockets_used",
	"node_sockstat_TCP_alloc",
	"node_sockstat_TCP_inuse",
	"node_sockstat_TCP_tw",
	"node_softnet_dropped_total",
	"node_softnet_times_squeezed_total",

	// ── conntrack / filefd / entropy ──
	"node_nf_conntrack_entries",
	"node_nf_conntrack_entries_limit",
	"node_filefd_allocated",
	"node_filefd_maximum",
	"node_entropy_available_bits",
	"node_arp_entries",

	// ── 运行队列 / 校时 ──
	"node_procs_running",
	"node_procs_blocked",
	"node_timex_offset_seconds",
	"node_timex_sync_status",

	// ── vmstat ──
	"node_vmstat_pgfault",
	"node_vmstat_pgmajfault",
	"node_vmstat_pswpin",
	"node_vmstat_pswpout",
	"node_vmstat_oom_kill", // 内存 USE 的「错误」项

	// ── uname / boot ──
	"node_uname_info",
	"node_boot_time_seconds",
}

// NodeExporterKeepRegex 采集器用的「只留这些」的正则（不含首尾锚点，Prometheus 的 relabel 自己整个匹配）
func NodeExporterKeepRegex() string { return strings.Join(NodeExporterMetrics, "|") }

// MetricOSInfo 是哪个系统：节点的由 K8s 报，不在 K8s 里的机器靠它
const MetricOSInfo = "node_os_info"

// MachineMetrics 不在 K8s 里的机器送来的只收这些：在 NodeExporterMetrics 之外多一样系统名
func MachineMetrics() []string {
	return append(append([]string{}, NodeExporterMetrics...), MetricOSInfo)
}

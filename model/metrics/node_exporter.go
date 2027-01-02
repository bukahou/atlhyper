package metrics

import (
	"slices"
	"strings"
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
	"node_disk_read_time_seconds_total",           // ÷ reads_completed = 平均读延迟
	"node_disk_write_time_seconds_total",          // ÷ writes_completed = 平均写延迟
	"node_disk_io_time_weighted_seconds_total",    // 速率 = 平均队列深度
	"node_disk_flush_requests_total",              // 刷写次数
	"node_disk_flush_requests_time_seconds_total", // ÷ 刷写次数 = 平均刷写耗时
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
	"node_hwmon_sensor_label", // 探头自己标的名字（如 CPU Temperature）
	"node_hwmon_chip_names",   // chip 路径 → 可读名（coretemp / nvme / rp1_adc / rpi_volt / pwmfan）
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

// MetricAgentMemory 外面的机器上，Agent 这个程序自己用着多少内存：Go 的运行时向系统要了、还没有还的。
// 名字与意思照 OpenTelemetry 的 go.memory.used；集群里的有 K8s 的用量可看，不送
const MetricAgentMemory = "go_memory_used_bytes"

// 软 RAID、ZFS、内存纠错：有的机器才有，没有的一行都不送。所以不在 NodeExporterMetrics 里：那一份少了哪一个都要报出来
const (
	MetricArrayState         = "node_md_state"          // 标签 device、state（active、inactive、recovering、resync、check），现在是那种的为 1
	MetricArrayDisks         = "node_md_disks"          // 标签 device、state（active、failed、spare）
	MetricArrayDisksRequired = "node_md_disks_required" // 该有几块
	MetricArrayBlocks        = "node_md_blocks"         // 重建到哪了：已经同步的 ÷ 一共的
	MetricArrayBlocksSynced  = "node_md_blocks_synced"
	MetricPoolState          = "node_zfs_zpool_state"               // 标签 zpool、state（online、degraded、faulted…），现在是那种的为 1
	MetricMemoryCorrected    = "node_edac_correctable_errors_total" // 标签 controller；开机以来
	MetricMemoryUncorrected  = "node_edac_uncorrectable_errors_total"
)

// RedundancyMetrics 软 RAID、ZFS、内存纠错的那几个
func RedundancyMetrics() []string {
	return []string{MetricArrayState, MetricArrayDisks, MetricArrayDisksRequired, MetricArrayBlocks, MetricArrayBlocksSynced,
		MetricPoolState, MetricMemoryCorrected, MetricMemoryUncorrected}
}

// MachineHardwareMetrics 不在 K8s 里的机器自己怎样：在 NodeExporterMetrics 之外多一样系统名
func MachineHardwareMetrics() []string {
	return append(append([]string{}, NodeExporterMetrics...), MetricOSInfo)
}

// 脚本跑没跑、成没成
const (
	// systemd 的定时器：node-exporter 的 systemd 采集项。每个单元、每种状态各一条，现在是那种状态的为 1
	MetricTimerLastTrigger = "node_systemd_timer_last_trigger_seconds" // 标签 name；开机之后没有触发过为 0
	MetricUnitState        = "node_systemd_unit_state"                 // 标签 name、state、type
	// cron 的：机器上的小命令 atlhyper-run 写的（atlhyper_master/machines/atlhyper-run.sh）；标签 script、user
	MetricScriptStarted  = "atlhyper_script_started_timestamp_seconds"   // 最近一次什么时候开始
	MetricScriptFinished = "atlhyper_script_finished_timestamp_seconds"  // 最近跑完的那一次什么时候跑完；下面三样都是它的
	MetricScriptRunStart = "atlhyper_script_run_start_timestamp_seconds" // 什么时候开始
	MetricScriptDuration = "atlhyper_script_run_duration_seconds"
	MetricScriptExitCode = "atlhyper_script_run_exit_code"
)

// ScriptMetrics 看脚本用的几样
func ScriptMetrics() []string {
	return []string{MetricTimerLastTrigger, MetricUnitState, MetricScriptStarted, MetricScriptFinished, MetricScriptRunStart, MetricScriptDuration, MetricScriptExitCode}
}

// Docker 容器：采集器的 docker_stats 接收器，只给在跑的。是哪个容器写在资源属性里
const (
	MetricContainerCPU      = "container.cpu.utilization"    // 百分比，一个核跑满是 100
	MetricContainerMemory   = "container.memory.usage.total" // 字节，不含文件缓存（与 docker stats 一样）
	MetricContainerRestarts = "container.restarts"
	MetricContainerUptime   = "container.uptime" // 秒
	// compose 起的容器带着的两个标签，同样在资源属性里
	LabelComposeProject = "compose.project"
	LabelComposeOneOff  = "compose.oneoff"
)

// 停着的容器 docker_stats 不给，看 Docker 放容器的目录：一个容器一个，删掉了就没有了。采集器的 file_stats 接收器
const (
	MetricFileCount   = "file.count" // 一共几个目录；一个都没有时也有这一条
	MetricFileChanged = "file.mtime" // 目录最近一次变过的时刻（秒）
	AttrFileName      = "file.name"  // 目录的名字，写在资源属性里
)

// DockerMetrics 看容器用的几样
func DockerMetrics() []string {
	return []string{MetricContainerCPU, MetricContainerMemory, MetricContainerRestarts, MetricContainerUptime, MetricFileCount, MetricFileChanged}
}

// MachineMetrics 不在 K8s 里的机器送来的指标只收这些
func MachineMetrics() []string {
	return slices.Concat(MachineHardwareMetrics(), []string{MetricAgentMemory}, RedundancyMetrics(), DiskHealthMetrics(), ProgramUsageMetrics(), ScriptMetrics(), DockerMetrics())
}

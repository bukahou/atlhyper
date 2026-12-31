package nodemetrics

import (
	"slices"
	"strings"
	"testing"

	"AtlHyper/model_v3/metrics"
)

// givenBy 哪一项给出哪些指标（node_exporter v1.13.1 的 collector/*_linux.go）。前缀长的排在前面
var givenBy = []struct{ prefix, collector string }{
	{"node_cpu_scaling_", "cpufreq"}, {"node_cpu_", "cpu"}, {"node_load", "loadavg"}, {"node_memory_", "meminfo"},
	{"node_disk_", "diskstats"}, {"node_filesystem_", "filesystem"},
	{"node_network_receive_", "netdev"}, {"node_network_transmit_", "netdev"}, {"node_network_", "netclass"},
	{"node_hwmon_", "hwmon"}, {"node_cooling_device_", "thermal_zone"}, {"node_pressure_", "pressure"},
	{"node_netstat_", "netstat"}, {"node_sockstat_", "sockstat"}, {"node_softnet_", "softnet"}, {"node_nf_conntrack_", "conntrack"},
	{"node_filefd_", "filefd"}, {"node_entropy_", "entropy"}, {"node_arp_", "arp"},
	{"node_procs_", "stat"}, {"node_boot_time_", "stat"}, {"node_timex_", "timex"}, {"node_vmstat_", "vmstat"}, {"node_uname_", "uname"},
	{"node_md_", "mdadm"}, {"node_zfs_", "zfs"}, {"node_edac_", "edac"},
}

// 我们用到的每个指标都有打开的一项给它；打开的每一项都有我们用到的指标，多的不开
func TestCollectors_ExactlyWhatWeUse(t *testing.T) {
	used := map[string]bool{}
	for _, name := range slices.Concat(metrics.NodeExporterMetrics, metrics.RedundancyMetrics()) {
		i := slices.IndexFunc(givenBy, func(g struct{ prefix, collector string }) bool { return strings.HasPrefix(name, g.prefix) })
		if i < 0 {
			t.Errorf("%s 由哪一项给？登记到 givenBy，并在 collectorNames 里打开", name)
			continue
		}
		if !slices.Contains(nodeNames, givenBy[i].collector) {
			t.Errorf("%s 由 %s 给，它没有打开", name, givenBy[i].collector)
		}
		used[givenBy[i].collector] = true
	}
	for _, name := range nodeNames {
		if !used[name] {
			t.Errorf("打开了 %s，没有用到它的指标", name)
		}
	}
}

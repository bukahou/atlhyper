package mac

import (
	"encoding/binary"
	"math"
	"regexp"

	dto "github.com/prometheus/client_model/go"
)

// NIC 一块网卡现在怎样
type NIC struct {
	Up    bool
	MTU   int
	Speed uint64 // 每秒多少位；说不出为 0
}

// physicalNIC 网线、无线、雷雳、USB 的网卡都叫 enN；VPN、隔空投送、虚拟机、网桥各有各的名字
var physicalNIC = regexp.MustCompile(`^en[0-9]+$`)

// traffic 库给的每块网卡的几样。没有发出去时丢了多少
var traffic = []string{
	"node_network_receive_bytes_total", "node_network_transmit_bytes_total", "node_network_receive_packets_total", "node_network_transmit_packets_total",
	"node_network_receive_errs_total", "node_network_transmit_errs_total", "node_network_receive_drop_total",
}

// network 雷雳口也各是一块网卡，平时都没有用着：一个字节都没有走过的不送
func (r reading) network(out reading, nics map[string]NIC) {
	used := map[string]bool{}
	for _, name := range traffic[:2] {
		for _, m := range r[name].GetMetric() {
			if device := label(m, "device"); m.GetCounter().GetValue() > 0 && physicalNIC.MatchString(device) {
				used[device] = true
			}
		}
	}
	for _, name := range traffic {
		out.keep(r[name], func(m *dto.Metric) bool { return used[label(m, "device")] })
	}
	for name, nic := range nics {
		if !used[name] {
			continue
		}
		up := 0.0
		if nic.Up {
			up = 1
		}
		out.gauge("node_network_up", up, "device", name)
		out.gauge("node_network_mtu_bytes", float64(nic.MTU), "device", name)
		if nic.Speed > 0 {
			out.gauge("node_network_speed_bytes", float64(nic.Speed)/8, "device", name)
		}
	}
}

// speedIn 从 sysctl NET_RT_IFLIST2 给的一条里取出速率：struct if_msghdr2 的头 32 字节，接着是 struct if_data64，
// 里面 8 个一字节的、mtu、metric 之后是 ifi_baudrate（xnu 的 bsd/net/if.h、if_var.h）
func speedIn(message []byte) uint64 {
	const at = 32 + 8 + 4 + 4
	if len(message) < at+8 {
		return 0
	}
	if speed := binary.LittleEndian.Uint64(message[at:]); speed != math.MaxUint32 { // 有的驱动（虚拟机的、比它快的）写成 32 位最大的那个数：不是真的速率
		return speed
	}
	return 0
}

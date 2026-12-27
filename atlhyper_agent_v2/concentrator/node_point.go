package concentrator

import (
	"time"

	"AtlHyper/model_v3/cluster"
	"AtlHyper/model_v3/metrics"
)

// NodePoint 一台节点的一份读数 → 这一分钟的点
func NodePoint(node *metrics.NodeMetrics, at time.Time) cluster.NodeMetricsPoint {
	pt := cluster.NodeMetricsPoint{
		Timestamp: at,
		// CPU
		CPUPct:    node.CPU.UsagePct,
		UserPct:   node.CPU.UserPct,
		SystemPct: node.CPU.SystemPct,
		IOWaitPct: node.CPU.IOWaitPct,
		Load1:     node.CPU.Load1,
		Load5:     node.CPU.Load5,
		Load15:    node.CPU.Load15,
		// Memory
		MemPct:       node.Memory.UsagePct,
		SwapUsagePct: node.Memory.SwapUsagePct,
		// Temperature
		CPUTempC: node.Temperature.CPUTempC,
		// PSI
		CPUSomePct: node.PSI.CPUSomePct,
		MemSomePct: node.PSI.MemSomePct,
		IOSomePct:  node.PSI.IOSomePct,
		// TCP
		TCPEstab:    node.TCP.CurrEstab,
		SocketsUsed: node.TCP.SocketsUsed,
	}

	// Disk（主磁盘）
	if d := node.GetPrimaryDisk(); d != nil {
		pt.DiskPct = d.UsagePct
		pt.DiskReadBps = d.ReadBytesPerSec
		pt.DiskWriteBps = d.WriteBytesPerSec
		pt.DiskIOUtilPct = d.IOUtilPct
	}

	// Network（聚合所有活跃非 lo 接口）
	for _, n := range node.Networks {
		if n.Active() {
			pt.NetRxBps += n.RxBytesPerSec
			pt.NetTxBps += n.TxBytesPerSec
			pt.NetRxPktSec += n.RxPktPerSec
			pt.NetTxPktSec += n.TxPktPerSec
		}
	}
	return pt
}

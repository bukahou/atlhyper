// node_levels.go 各节点的读数：原始读数 + 派生值 + 各读数的等级
package infra

import (
	"context"

	"AtlHyper/atlhyper_master/detect/hosthealth"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/cluster"
	"AtlHyper/model/metrics"
)

// ListNodeMetricsViews 节点指标附上派生值与等级（阈值见 metrics_thresholds.go）。
// 集群还没有快照、存储还没就绪时返回 model.ErrSnapshotNotReady；在上报、只是一台节点都没有读数时是空的一张表。
func (q *OTelQuery) ListNodeMetricsViews(_ context.Context, clusterID string) ([]model.NodeMetricsView, error) {
	snap, err := q.store.GetSnapshot(clusterID)
	if err != nil {
		return nil, err
	}
	readings := nodeReadings(snap)
	if readings == nil && (snap == nil || snap.OTel == nil || snap.OTel.Unread(cluster.OTelSignalNodeMetrics)) {
		return nil, model.ErrSnapshotNotReady
	}
	return q.buildNodeViews(clusterID, snap, readings), nil
}

// DiskForecaster 各块盘照现在的速度大约哪天满（capacity.Service 满足）
type DiskForecaster interface {
	// DiskOutlook host 是节点或机器的名字
	DiskOutlook(clusterID, host string, v *metrics.DiskVolume) model.DiskOutlook
}

// HealthSource 每块盘的健康、软 RAID、ZFS、内存纠错（hosthealth.Book 满足）
type HealthSource interface {
	View(clusterID string, nm *metrics.NodeMetrics, volumes []model.NodeVolume, outside bool) model.HostHealth
}

// outlookOf 一台机器上各块盘的预测；没接上预测时为 nil
func outlookOf(f DiskForecaster, clusterID, host string) model.DiskOutlookOf {
	if f == nil {
		return nil
	}
	return func(v *metrics.DiskVolume) model.DiskOutlook { return f.DiskOutlook(clusterID, host, v) }
}

// nodeMetricsView 单节点：采集项没采到、还没有数的读数等级为 unknown，⛔ 不按零值判成正常
func nodeMetricsView(nm *metrics.NodeMetrics, outlook model.DiskOutlookOf) model.NodeMetricsView {
	un := unavailableSections(nm)
	view := model.NodeMetricsView{NodeMetrics: withEmptyArrays(*nm), NIC: nodeNICView(nm), Volumes: model.NodeVolumesOf(nm, outlook)}
	view.Health = (*hosthealth.Book)(nil).View("", nm, view.Volumes, false)
	if i := model.VolumeToName(view.Volumes); i >= 0 {
		view.NamedVolume = &i
	}
	if i := nm.PrimaryDiskIndex(); i >= 0 {
		view.PrimaryDiskIndex = &i
	}

	lv := model.NodeLevels{
		CPU: model.HardwareUnknown, CPULoad: model.HardwareUnknown, IOWait: model.HardwareUnknown,
		Memory: model.HardwareUnknown, Swap: model.HardwareUnknown, OOMKill: model.HardwareUnknown,
		Disks: make([]model.NodeDiskLevels, len(nm.Disks)),
		PSI: model.NodePSILevels{
			CPUSome: model.HardwareUnknown, MemSome: model.HardwareUnknown, MemFull: model.HardwareUnknown,
			IOSome: model.HardwareUnknown, IOFull: model.HardwareUnknown,
		},
		VMStat: model.NodeVMStatLevels{
			MajorFaults: model.HardwareUnknown, SwapIn: model.HardwareUnknown, SwapOut: model.HardwareUnknown,
		},
		FileFD: model.HardwareUnknown, Conntrack: model.HardwareUnknown,
		ProcsBlocked: model.HardwareUnknown, TimeSync: model.HardwareUnknown, Entropy: model.HardwareUnknown,
	}
	if nm.HasRates(metrics.SectionCPU) {
		lv.CPU = model.ResourceLevel(nm.CPU.UsagePct)
		if nm.OnLinux() {
			lv.IOWait = model.WarnWhen(nm.CPU.IOWaitPct > iowaitWarnPct)
		}
	}
	if !un[metrics.SectionCPU] {
		if nm.CPU.Cores > 0 {
			perCore := hwRound(nm.CPU.Load1/float64(nm.CPU.Cores), 2)
			view.CPULoadPerCore = &perCore
			lv.CPULoad = model.LevelByThreshold(perCore, cpuLoadWarnPerCore, cpuLoadCritPerCore)
		}
	}
	// macOS 把内存用到九成、交换区按需要才变大都是平常的样子，按占了多少判会一直说吃紧
	if !un[metrics.SectionMemory] && nm.OnLinux() {
		lv.Memory = model.ResourceLevel(nm.Memory.UsagePct)
		lv.Swap = model.ResourceLevel(nm.Memory.SwapUsagePct)
		// OOM 是累计次数：发生过就留痕，使用率回落后这是唯一的现场
		lv.OOMKill = model.CritWhen(nm.Memory.OOMKillTotal > 0)
	}
	for i := range nm.Disks {
		if un[metrics.SectionDisks] {
			lv.Disks[i] = model.NodeDiskLevels{Usage: model.HardwareUnknown, Inode: model.HardwareUnknown, IOUtil: model.HardwareUnknown}
			continue
		}
		d := &nm.Disks[i]
		lv.Disks[i] = model.NodeDiskLevels{
			Usage:  model.ResourceLevel(d.UsagePct),
			Inode:  model.HardwareUnknown,
			IOUtil: model.HardwareUnknown,
		}
		if !nm.OnLinux() {
			continue // 没有文件数的上限，也不说忙着多久
		}
		lv.Disks[i].Inode = model.ResourceLevel(d.InodeUsagePct)
		if nm.HasRates(metrics.SectionDisks) {
			lv.Disks[i].IOUtil = model.ResourceLevel(d.IOUtilPct)
		}
	}
	for i := range view.Volumes {
		for _, row := range view.Volumes[i].Volume.Rows {
			lv.Disks[row].Usage = view.Volumes[i].Level
		}
	}
	if nm.HasRates(metrics.SectionPSI) {
		psi := func(v float64) model.HardwareStatus { return model.LevelByThreshold(v, psiWarnPct, psiCritPct) }
		lv.PSI = model.NodePSILevels{
			CPUSome: psi(nm.PSI.CPUSomePct), MemSome: psi(nm.PSI.MemSomePct), MemFull: psi(nm.PSI.MemFullPct),
			IOSome: psi(nm.PSI.IOSomePct), IOFull: psi(nm.PSI.IOFullPct),
		}
	}
	if nm.HasRates(metrics.SectionVMStat) {
		// 有换页就值得看一眼（K8s 节点默认不开 swap）
		lv.VMStat = model.NodeVMStatLevels{
			MajorFaults: model.CritWhen(nm.VMStat.PgMajFaultPerSec > majorFaultCritPerSec),
			SwapIn:      model.WarnWhen(nm.VMStat.PswpInPerSec > 0),
			SwapOut:     model.WarnWhen(nm.VMStat.PswpOutPerSec > 0),
		}
	}
	if !un[metrics.SectionSystem] && nm.OnLinux() {
		systemLevels(&nm.System, &view, &lv)
	}
	view.Levels = lv
	return view
}

// systemLevels 文件句柄 / 连接跟踪表 / D 状态进程 / 校时 / 熵
func systemLevels(sys *metrics.NodeSystem, view *model.NodeMetricsView, lv *model.NodeLevels) {
	switch {
	case sys.FilefdUnlimited:
		lv.FileFD = model.HardwareGood
	case sys.FilefdMax > 0:
		pct := hwRound(float64(sys.FilefdAllocated)/float64(sys.FilefdMax)*100, 2)
		view.FileFDUsagePct = &pct
		lv.FileFD = model.ResourceLevel(pct)
	}
	if sys.ConntrackLimit > 0 {
		pct := hwRound(float64(sys.ConntrackEntries)/float64(sys.ConntrackLimit)*100, 2)
		view.ConntrackUsagePct = &pct
		lv.Conntrack = model.ResourceLevel(pct)
	}
	// D 状态进程：进程卡在不可中断 IO 上，是磁盘出问题的早期信号
	lv.ProcsBlocked = model.WarnWhen(sys.ProcsBlocked > 0)
	// 时钟漂移会让日志与 trace 的时间线对不上；没读到对时状态的不算没在对时
	if sys.TimeSynced || sys.TimeSyncKnown {
		lv.TimeSync = model.CritWhen(!sys.TimeSynced)
	}
	lv.Entropy = model.CritWhen(sys.EntropyBits < entropyLowBits)
}

// unavailableSections Agent 声明采集失败的 section
func unavailableSections(nm *metrics.NodeMetrics) map[string]bool {
	un := make(map[string]bool, len(nm.Unavailable))
	for _, sec := range nm.Unavailable {
		un[sec] = true
	}
	return un
}

// withEmptyArrays 接口里的数组字段总是数组：代理没采到时这些切片为 nil，编码出来是 null。
// 只改副本（Hardware 先复制再改），快照由多个读者共享，⛔ 不就地修改。
func withEmptyArrays(nm metrics.NodeMetrics) metrics.NodeMetrics {
	if nm.Disks == nil {
		nm.Disks = []metrics.NodeDisk{}
	}
	if nm.Networks == nil {
		nm.Networks = []metrics.NodeNetwork{}
	}
	if nm.Temperature.Sensors == nil {
		nm.Temperature.Sensors = []metrics.TempSensor{}
	}
	if nm.Hardware != nil {
		hw := *nm.Hardware
		if hw.Fans == nil {
			hw.Fans = []metrics.FanSensor{}
		}
		if hw.Cooling == nil {
			hw.Cooling = []metrics.CoolingDevice{}
		}
		nm.Hardware = &hw
	}
	return nm
}

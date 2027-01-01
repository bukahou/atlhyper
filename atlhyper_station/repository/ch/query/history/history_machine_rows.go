package history

import (
	"cmp"
	"slices"
	"strings"

	nodequery "AtlHyper/atlhyper_station/repository/ch/query/node"
	"AtlHyper/atlhyper_station/repository/ch/query/sqlpart"
	"AtlHyper/model/history"
	"AtlHyper/model/metrics"
)

// machineRows 一台机器一小时里查到的各行，按项分好
type machineRows struct {
	single map[string]history.Band            // CPU、内存、负载、收、发
	named  map[string]map[string]history.Band // 传感器、挂载点、盘的读与写：项 → 名字
}

func (m *machineRows) add(kind, name string, b history.Band) {
	if name == "" {
		if m.single == nil {
			m.single = map[string]history.Band{}
		}
		m.single[kind] = b
		return
	}
	if m.named == nil {
		m.named = map[string]map[string]history.Band{}
	}
	if m.named[kind] == nil {
		m.named[kind] = map[string]history.Band{}
	}
	m.named[kind][name] = b
}

// hour 拼成一台机器一小时的读数
func (m *machineRows) hour(at int64, node string, facts *machineFacts) history.MachineHour {
	if facts == nil {
		facts = &machineFacts{}
	}
	out := history.MachineHour{
		Hour: at, Node: node, MemoryBytes: facts.memoryBytes,
		CPU: percentBand(m.single[machineCPU]), Memory: percentBand(m.single[machineMemory]), Load: m.single[machineLoad],
		Temp:  hottestCPUBand(m.named[machineTemp], facts.chips),
		NetRx: m.single[machineRx], NetTx: m.single[machineTx],
		Mounts: m.mounts(facts), Disks: m.disks(facts),
	}
	out.Round()
	return out
}

func percentBand(b history.Band) history.Band {
	return history.Band{Lo: sqlpart.Clamp(b.Lo, 0, 100), Avg: sqlpart.Clamp(b.Avg, 0, 100), Hi: sqlpart.Clamp(b.Hi, 0, 100), N: b.N}
}

// hottestCPUBand CPU 类传感器里最热的一个：平均、最高各取各传感器里最高的（同 cpuTempSeries），最低取平均最高的那一个的
func hottestCPUBand(sensors map[string]history.Band, chips map[string]string) history.Band {
	var out history.Band
	for chip, b := range sensors {
		s := metrics.TempSensor{Chip: chip, ChipName: chips[chip]}
		if s.Class() != metrics.TempClassCPU || b.N == 0 {
			continue
		}
		peak := max(out.Hi, b.Hi)
		if out.N == 0 || b.Avg > out.Avg {
			out = b
		}
		out.Hi = peak
	}
	return out
}

// mounts 各块已挂载的盘：同一个设备挂在几处时只留路径最短的（一样长时按字母）；给 Pod 挂的存储卷不算
func (m *machineRows) mounts(facts *machineFacts) []history.MountHour {
	byDevice := map[string]metrics.NodeDisk{}
	for _, d := range facts.disks {
		if _, read := m.named[machineMount][d.MountPoint]; !read || metrics.PodVolumeMount(d.MountPoint) {
			continue
		}
		had, ok := byDevice[d.Device]
		if !ok || cmp.Or(cmp.Compare(len(d.MountPoint), len(had.MountPoint)), strings.Compare(d.MountPoint, had.MountPoint)) < 0 {
			byDevice[d.Device] = d
		}
	}
	out := make([]history.MountHour, 0, len(byDevice))
	for _, d := range byDevice {
		out = append(out, history.MountHour{Mount: d.MountPoint, Device: d.Device, Bytes: d.TotalBytes, Used: percentBand(m.named[machineMount][d.MountPoint])})
	}
	slices.SortFunc(out, func(a, b history.MountHour) int { return strings.Compare(a.Mount, b.Mount) })
	return out
}

// disks 这台机器自己的各块整盘的读写，标出主磁盘（主磁盘是哪种设备都留着）
func (m *machineRows) disks(facts *machineFacts) []history.DiskHour {
	devices := map[string]bool{}
	for _, kind := range []string{machineRead, machineWrite} {
		for dev := range m.named[kind] {
			if nodequery.IsWholeBlockDevice(dev) {
				devices[dev] = true
			}
		}
	}
	whole := make([]string, 0, len(devices))
	for dev := range devices {
		whole = append(whole, dev)
	}
	slices.Sort(whole)
	primary := nodequery.PrimaryIODevice(facts.disks, func() []string { return whole })
	out := make([]history.DiskHour, 0, len(whole))
	for _, dev := range whole {
		if !metrics.OwnDisk(dev) && dev != primary {
			continue
		}
		out = append(out, history.DiskHour{Device: dev, Read: m.named[machineRead][dev], Write: m.named[machineWrite][dev], Primary: dev == primary})
	}
	return out
}

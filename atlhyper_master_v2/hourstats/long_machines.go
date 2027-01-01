// long_machines.go 一台机器更长的历史：由存着的各格写成曲线，键与现查时的同一组。

package hourstats

import (
	"context"
	"slices"
	"strings"
	"time"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model_v3/history"
	"AtlHyper/model_v3/metrics"
)

// machineCurves 存着的有哪几条。现查时另有的 cpuUser 等拆开的几条与 memPressure 不存，键不出现
var machineCurves = []string{"cpu", "memory", "load", "temp", "tempMax", "disk", "diskIO", "diskRead", "diskWrite", "network", "netRx", "netTx"}

// MachineHistory 见 service.QueryHistory
func (s *Service) MachineHistory(ctx context.Context, clusterID, node string, from, to time.Time) (*model.NodeMetricsHistoryResponse, error) {
	now := s.now()
	g := gridOf(from, to, now)
	cells, err := s.cells(ctx, clusterID, history.PartMachines, g)
	if err != nil {
		return nil, err
	}
	out := &model.NodeMetricsHistoryResponse{NodeName: node, Start: g.from, End: g.end(now), HistorySpan: s.historySpan(clusterID, history.PartMachines, g),
		Data: map[string][]model.TimeSeriesPoint{}, NICDrops: []model.NICDropMark{}}
	for _, key := range machineCurves {
		out.Data[key] = []model.TimeSeriesPoint{}
	}
	curves := machineCurveBuilder{out: out, mounts: map[string]*model.MountHistory{}, disks: map[string]*model.DiskHistory{}}
	for i := range cells {
		for j := range cells[i].stats.Machines {
			if m := &cells[i].stats.Machines[j]; m.Node == node {
				curves.add(cellPoint{at: time.Unix(cells[i].at, 0).UTC().Format(time.RFC3339), hours: hoursIn(m, &cells[i], g)}, m)
			}
		}
	}
	curves.finish()
	return out, nil
}

// hoursIn 按天的一格里这台只有几个小时有数，满一天的为 0。读数每分钟一份，按最多的那一项算：别的机器有数、它关着的小时不算
func hoursIn(m *history.MachineHour, c *periodCell, g grid) int {
	if g.step == time.Hour {
		return 0
	}
	hours := int((max(m.CPU.N, m.Memory.N, m.Load.N) + 59) / 60)
	if hours == 0 {
		hours = c.hours
	}
	if hours >= 24 {
		return 0
	}
	return hours
}

// cellPoint 一格的时刻与它不满一天时的小时数：写成各条曲线上的点
type cellPoint struct {
	at    string
	hours int
}

func (c cellPoint) of(b history.Band) model.TimeSeriesPoint {
	return model.TimeSeriesPoint{Timestamp: c.at, Value: b.Avg, Min: &b.Lo, Max: &b.Hi, Hours: c.hours}
}

func (c cellPoint) bare(value float64) model.TimeSeriesPoint {
	return model.TimeSeriesPoint{Timestamp: c.at, Value: value, Hours: c.hours}
}

// machineCurveBuilder 一格一格加到响应上
type machineCurveBuilder struct {
	out    *model.NodeMetricsHistoryResponse
	mounts map[string]*model.MountHistory
	disks  map[string]*model.DiskHistory
}

func (b machineCurveBuilder) add(at cellPoint, m *history.MachineHour) {
	b.band(at, "cpu", m.CPU)
	b.band(at, "memory", m.Memory)
	b.band(at, "load", m.Load)
	b.band(at, "temp", m.Temp)
	if m.Temp.N > 0 {
		b.point("tempMax", at.bare(m.Temp.Hi))
	}
	b.pair(at, "network", [2]string{"netRx", "netTx"}, m.NetRx, m.NetTx)
	for _, mount := range m.Mounts {
		if metrics.PodVolumeMount(mount.Mount) { // 早先存下的里有；Station 现在不给了
			continue
		}
		if mount.Mount == "/" {
			b.band(at, "disk", mount.Used)
		}
		h := b.mounts[mount.Mount]
		if h == nil {
			h = &model.MountHistory{Mount: mount.Mount, Used: []model.TimeSeriesPoint{}}
			b.mounts[mount.Mount] = h
		}
		h.Device, h.TotalBytes = mount.Device, mount.Bytes
		h.Used = append(h.Used, bandPoints(at, mount.Used)...)
	}
	if slices.ContainsFunc(m.Disks, func(d history.DiskHour) bool { return d.Primary }) {
		for _, h := range b.disks {
			h.Primary = false
		}
	}
	for _, disk := range m.Disks {
		if !disk.Primary && !metrics.OwnDisk(disk.Device) {
			continue
		}
		if disk.Primary {
			b.pair(at, "diskIO", [2]string{"diskRead", "diskWrite"}, disk.Read, disk.Write)
		}
		h := b.disks[disk.Device]
		if h == nil {
			h = &model.DiskHistory{Device: disk.Device, Read: []model.TimeSeriesPoint{}, Write: []model.TimeSeriesPoint{}}
			b.disks[disk.Device] = h
		}
		h.Primary = disk.Primary || h.Primary
		h.Read, h.Write = append(h.Read, bandPoints(at, disk.Read)...), append(h.Write, bandPoints(at, disk.Write)...)
	}
}

// bandPoints 一份读数都没有的不出点
func bandPoints(at cellPoint, band history.Band) []model.TimeSeriesPoint {
	if band.N == 0 {
		return nil
	}
	return []model.TimeSeriesPoint{at.of(band)}
}

func (b machineCurveBuilder) point(key string, p model.TimeSeriesPoint) {
	b.out.Data[key] = append(b.out.Data[key], p)
}

func (b machineCurveBuilder) band(at cellPoint, key string, band history.Band) {
	b.out.Data[key] = append(b.out.Data[key], bandPoints(at, band)...)
}

// pair 一进一出两条，与合起来的那一条：两边的最高未必在同一刻，合起来的只有平均
func (b machineCurveBuilder) pair(at cellPoint, total string, keys [2]string, in, out history.Band) {
	b.band(at, keys[0], in)
	b.band(at, keys[1], out)
	if in.N > 0 || out.N > 0 {
		b.point(total, at.bare(in.Avg+out.Avg))
	}
}

// finish 各个分区按路径、各块盘按名字排
func (b machineCurveBuilder) finish() {
	for _, h := range b.mounts {
		b.out.Mounts = append(b.out.Mounts, *h)
	}
	for _, h := range b.disks {
		b.out.Disks = append(b.out.Disks, *h)
	}
	slices.SortFunc(b.out.Mounts, func(x, y model.MountHistory) int { return strings.Compare(x.Mount, y.Mount) })
	slices.SortFunc(b.out.Disks, func(x, y model.DiskHistory) int { return strings.Compare(x.Device, y.Device) })
}

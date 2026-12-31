// days.go 一天里的各个小时合成一天：最低取最低、最高取最高、平均按份数加权，请求数与耗时分布相加。一天从 UTC 0 点算起。

package history

import (
	"maps"
	"math"
	"slices"
	"strings"

	"AtlHyper/model_v3/apm"
)

// DayScheme 合成一天的算法的版本：变了要加一，主控据此把小时还在的那些天重新合一次
const DayScheme = 1

// DayStats 存着的一天：一份只有一样
type DayStats struct {
	Machines []MachineHour `json:"machines,omitempty"`
	Sites    []SiteHour    `json:"sites,omitempty"`
	Services []ServiceDay  `json:"services,omitempty"`
}

// ServiceDay 一个服务的一天：合起来的统计（Hour 是那天 0 点），另带忙闲与最慢的一小时——坏了一小时的那天，整天的 P95 看不出来
type ServiceDay struct {
	apm.HourService
	// FewestRequests / MostRequests 各小时请求数的最低、最高（有采样时是估计的个数）；这个集群有数而它没有请求的小时算 0
	FewestRequests int64 `json:"nlo"`
	MostRequests   int64 `json:"nhi"`
	// SlowestHour P95 最高的是哪一小时（整点，Unix 秒），与那一小时的 P95（毫秒）、请求数：只有一两个请求的不能当真
	SlowestHour     int64   `json:"sh,omitempty"`
	SlowestP95Ms    float64 `json:"sp,omitempty"`
	SlowestRequests int64   `json:"sn,omitempty"`
}

// roundedBand 一项读数与它存几位小数
type roundedBand struct {
	*Band
	decimals int
}

func (m *MachineHour) bands() []roundedBand {
	return []roundedBand{{&m.CPU, 1}, {&m.Memory, 1}, {&m.Load, 2}, {&m.Temp, 1}, {&m.NetRx, 0}, {&m.NetTx, 0}}
}

// Round 各项按该存的位数舍入
func (m *MachineHour) Round() {
	for _, b := range m.bands() {
		*b.Band = b.Rounded(b.decimals)
	}
	for i := range m.Mounts {
		m.Mounts[i].Used = m.Mounts[i].Used.Rounded(1)
	}
	for i := range m.Disks {
		m.Disks[i].Read, m.Disks[i].Write = m.Disks[i].Read.Rounded(0), m.Disks[i].Write.Rounded(0)
	}
}

// add 并进同一台机器更晚的一小时；一共多大、哪块是主磁盘取最近的
func (m *MachineHour) add(h MachineHour) {
	later := h.bands()
	for i, b := range m.bands() {
		b.Add(*later[i].Band)
	}
	if h.MemoryBytes > 0 {
		m.MemoryBytes = h.MemoryBytes
	}
	for _, mount := range h.Mounts {
		i := slices.IndexFunc(m.Mounts, func(o MountHour) bool { return o.Mount == mount.Mount })
		if i < 0 {
			m.Mounts = append(m.Mounts, mount)
			continue
		}
		m.Mounts[i].Device, m.Mounts[i].Bytes = mount.Device, mount.Bytes
		m.Mounts[i].Used.Add(mount.Used)
	}
	if slices.ContainsFunc(h.Disks, func(d DiskHour) bool { return d.Primary }) {
		for i := range m.Disks {
			m.Disks[i].Primary = false
		}
	}
	for _, disk := range h.Disks {
		i := slices.IndexFunc(m.Disks, func(o DiskHour) bool { return o.Device == disk.Device })
		if i < 0 {
			m.Disks = append(m.Disks, disk)
			continue
		}
		m.Disks[i].Read.Add(disk.Read)
		m.Disks[i].Write.Add(disk.Write)
		m.Disks[i].Primary = disk.Primary || m.Disks[i].Primary
	}
}

// MachinesOfDay 各台机器的一天，按名字排；hours 从早到晚，day 是那天 0 点
func MachinesOfDay(day int64, hours []MachineHour) []MachineHour {
	byNode := map[string]*MachineHour{}
	for _, h := range hours {
		if byNode[h.Node] == nil {
			byNode[h.Node] = &MachineHour{Hour: day, Node: h.Node}
		}
		byNode[h.Node].add(h)
	}
	out := make([]MachineHour, 0, len(byNode))
	for _, node := range slices.Sorted(maps.Keys(byNode)) {
		byNode[node].Round()
		out = append(out, *byNode[node])
	}
	return out
}

// SitesOfDay 各后端的一天，按后端排
func SitesOfDay(day int64, hours []SiteHour) []SiteHour {
	byBackend := map[string]*SiteHour{}
	for _, h := range hours {
		if byBackend[h.Backend] == nil {
			byBackend[h.Backend] = &SiteHour{Hour: day, Backend: h.Backend}
		}
		byBackend[h.Backend].AddSite(h)
	}
	out := make([]SiteHour, 0, len(byBackend))
	for _, backend := range slices.Sorted(maps.Keys(byBackend)) {
		out = append(out, *byBackend[backend])
	}
	return out
}

// serviceSum 一个服务几个小时加起来
type serviceSum struct {
	day     ServiceDay
	latency apm.LatencyCounts
	sampled bool
	total   float64 // 估计一共几个（没有采样时就是收到的）
	hours   int
}

func (s *serviceSum) add(h apm.HourService) error {
	d := &s.day
	requests := int64(math.Round(h.Total()))
	if s.hours++; s.hours == 1 {
		d.HourService = apm.HourService{Hour: d.Hour, Name: h.Name, Namespace: h.Namespace, Environment: h.Environment, RequestStats: apm.RequestStats{MinNs: h.MinNs}}
		d.FewestRequests = requests
	}
	d.FewestRequests, d.MostRequests = min(d.FewestRequests, requests), max(d.MostRequests, requests)
	d.Count += h.Count
	d.Errors += h.Errors
	d.SumNs += h.SumNs
	d.MinNs, d.MaxNs = min(d.MinNs, h.MinNs), max(d.MaxNs, h.MaxNs)
	d.LatestNs, d.LatestSlowNs = max(d.LatestNs, h.LatestNs), max(d.LatestSlowNs, h.LatestSlowNs)
	d.Workload, d.K8sNamespace, d.WorkloadRef, d.Pod = h.Workload, h.K8sNamespace, h.WorkloadRef, h.Pod
	s.sampled = s.sampled || h.Estimated > 0
	s.total += h.Total()

	var one apm.LatencyCounts
	if err := one.Add(h.Latency, h.MinNs, h.MaxNs); err != nil {
		return err
	}
	if p95 := apm.RoundTo(one.QuantileMs(0.95), 2); p95 > d.SlowestP95Ms {
		d.SlowestHour, d.SlowestP95Ms, d.SlowestRequests = h.Hour, p95, requests
	}
	return s.latency.Add(h.Latency, h.MinNs, h.MaxNs)
}

// ServicesOfDay 各服务（分环境）的一天，按名字、命名空间、环境排。byHour 一小时一份、从早到晚，只放集群有数的小时：
// 哪一小时里没有它，它那一小时就是 0 个请求
func ServicesOfDay(day int64, byHour [][]apm.HourService) ([]ServiceDay, error) {
	sums := map[apm.ServiceRef]*serviceSum{}
	for _, services := range byHour {
		for _, h := range services {
			ref := apm.ServiceRef{Namespace: h.Namespace, Name: h.Name, Environment: h.Environment}
			if sums[ref] == nil {
				sums[ref] = &serviceSum{day: ServiceDay{HourService: apm.HourService{Hour: day}}}
			}
			if err := sums[ref].add(h); err != nil {
				return nil, err
			}
		}
	}
	out := make([]ServiceDay, 0, len(sums))
	for _, s := range sums {
		if s.hours < len(byHour) {
			s.day.FewestRequests = 0
		}
		if s.sampled {
			s.day.Estimated = s.total
		}
		s.day.Latency = s.latency.Encoded()
		out = append(out, s.day)
	}
	slices.SortFunc(out, func(a, b ServiceDay) int {
		return strings.Compare(a.Name+"\x00"+a.Namespace+"\x00"+a.Environment, b.Name+"\x00"+b.Namespace+"\x00"+b.Environment)
	})
	return out, nil
}

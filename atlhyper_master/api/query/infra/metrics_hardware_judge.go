package infra

// metrics_hardware_judge.go 一个温度探头高不高：看最近十分钟的平均；有自己的线照线判，没有线的只和别的节点上同一种探头比

import (
	"slices"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/metrics"
)

const (
	// tempAboveOthersC 没有线的探头比别的节点（中间那个）高出这么多度才提醒
	tempAboveOthersC = 15.0
	// minTempPeers 别的节点至少要有几台有这种探头才比
	minTempPeers = 2
)

// probePeers 各种探头在各节点上的十分钟平均：探头种类 → 节点 → 度数（一台上有几个时取最热的）
type probePeers map[string]map[string]float64

// probeKind 同一种探头：同一个芯片名、同一个探头名（自己标的名字，没标的用编号）
func probeKind(s metrics.TempSensor) string {
	chip, name := s.ChipName, s.Label
	if chip == "" {
		chip = s.Chip
	}
	if name == "" {
		name = s.Sensor
	}
	return chip + "\x00" + name
}

func probePeersOf(nodes []metrics.NodeMetrics) probePeers {
	out := probePeers{}
	for i := range nodes {
		for _, s := range nodes[i].Temperature.Sensors {
			if s.AvgC == nil {
				continue
			}
			kind := probeKind(s)
			if out[kind] == nil {
				out[kind] = map[string]float64{}
			}
			if was, ok := out[kind][nodes[i].NodeName]; !ok || *s.AvgC > was {
				out[kind][nodes[i].NodeName] = *s.AvgC
			}
		}
	}
	return out
}

// above node 上的这个探头比别的节点（中间那个）高多少度，低的为负；可比的节点不够为 nil
func (p probePeers) above(node string, s metrics.TempSensor) *float64 {
	var others []float64
	for name, avg := range p[probeKind(s)] {
		if name != node {
			others = append(others, avg)
		}
	}
	if s.AvgC == nil || len(others) < minTempPeers {
		return nil
	}
	slices.Sort(others)
	middle := others[len(others)/2]
	if len(others)%2 == 0 {
		middle = (others[len(others)/2-1] + middle) / 2
	}
	diff := hwRound(*s.AvgC-middle, 1)
	return &diff
}

func ownLimits(s metrics.TempSensor) bool { return s.MaxC > 0 || s.CritC > 0 }

// samePart 量的是同一个部件：都是 CPU 的，或同一个芯片上的
func samePart(a, b metrics.TempSensor) bool {
	return a.Chip == b.Chip || a.Class() == metrics.TempClassCPU && b.Class() == metrics.TempClassCPU
}

// judgeTemp 一个探头的线与等级。fallback 是这种硬件上这一类的线。没有平均、没有线又没得比的是 unknown：有读数，没判过
func judgeTemp(node string, sensors []metrics.TempSensor, s metrics.TempSensor, fallback tempThreshold, peers probePeers) (limit tempThreshold, status model.HardwareStatus) {
	lined := s
	if whole := wholeDisk(sensors, s); whole != nil && !ownLimits(s) { // 盘里的点没有自己的上限，用整盘的
		lined = *whole
	}
	partLined := slices.ContainsFunc(sensors, func(o metrics.TempSensor) bool { return ownLimits(o) && samePart(o, s) })
	if ownLimits(lined) || !partLined {
		limit.max, limit.crit = resolveTempLimits(lined.MaxC, lined.CritC, fallback)
	}
	switch {
	case s.AvgC == nil:
		return limit, model.HardwareUnknown
	case limit.crit > 0:
		return limit, tempStatus(*s.AvgC, limit.max, limit.crit)
	case partLined: // 这个部件好不好看有线的那个
		return limit, model.HardwareUnknown
	}
	if diff := peers.above(node, s); diff != nil {
		return limit, model.WarnWhen(*diff >= tempAboveOthersC)
	}
	return limit, model.HardwareUnknown
}

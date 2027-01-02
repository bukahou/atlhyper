package infra

// metrics_hardware_temperature.go 硬件健康里的温度：一类传感器成一格、逐个判定、上限从哪来

import (
	"math"
	"strings"

	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/model/metrics"
)

// tempCell 取某一类传感器里最需要关注的一个成格：先按状态取最差，同档再取最热。
// 该类没有传感器 → nil。格子里的读数是现在的，好不好按十分钟的平均。
//
// 不能只取最热：同一类里各传感器的健康线可以相差 30°C 以上（机械盘 50 / NVMe 84），
// 55°C 已超线的机械盘会藏在 58°C 仍正常的 NVMe 后面，格子和 overall 一起显示绿色。
//
// 一块 NVMe 只看整盘的那一个（wholeDisk）：盘里各点报几个、热多少由型号决定，也不报自己的上限，几台放在一起比不出什么。
func tempCell(nm *metrics.NodeMetrics, class metrics.TempSensorClass, fallback tempThreshold, peers probePeers) *model.HardwareTempCell {
	sensors := nm.Temperature.Sensors
	var pick *model.HardwareTempCell
	for i := range sensors {
		s := sensors[i]
		if s.Class() != class {
			continue
		}
		if whole := wholeDisk(sensors, s); whole != nil && whole.Sensor != s.Sensor {
			continue
		}
		limit, status := judgeTemp(nm.NodeName, sensors, s, fallback, peers)
		cell := &model.HardwareTempCell{
			Value:  s.CurrentC,
			Avg:    s.AvgC,
			Max:    limit.max,
			Crit:   limit.crit,
			Label:  sensorLabel(s, class),
			Probe:  s.Label,
			Status: status,
		}
		if above := peers.above(nm.NodeName, s); above != nil && *above > 0 {
			cell.AboveOthers = above
		}
		if pick == nil || moreConcerning(cell.Status, cell.Value, pick.Status, pick.Value) {
			pick = cell
		}
	}
	return pick
}

// wholeDiskSensor NVMe 的几个温度里表示整盘的那一个（规范里的 Composite Temperature），其余是盘里各点的
const wholeDiskSensor = "temp1"

// wholeDisk s 所在的那块盘整盘的温度；不是盘、或者这块盘没报整盘的 → nil
func wholeDisk(sensors []metrics.TempSensor, s metrics.TempSensor) *metrics.TempSensor {
	if s.Class() != metrics.TempClassDisk {
		return nil
	}
	for i := range sensors {
		if sensors[i].Chip == s.Chip && sensors[i].Sensor == wholeDiskSensor {
			return &sensors[i]
		}
	}
	return nil
}

// resolveTempLimits 阈值来源优先级：传感器自报 > 画像表。
// 只有 crit 没有 max 的传感器（Intel coretemp 常见），把 crit 的 90% 当提前量。
// 只有 max 没有 crit 时对称处理：crit 至少为 max÷0.9 —— 画像 crit 可能低于自报 max
// （实测 r8169 网卡自报 max=120，其他档 crit=95），直接套用会得到 120/95，越过 95 就跳过 warn 直接 crit。
func resolveTempLimits(sensorMax, sensorCrit float64, fallback tempThreshold) (max, crit float64) {
	switch {
	case sensorMax > 0 && sensorCrit > 0:
		return sensorMax, sensorCrit
	case sensorMax > 0:
		return sensorMax, math.Max(fallback.crit, hwRound(sensorMax/0.9, 2))
	case sensorCrit > 0:
		return hwRound(sensorCrit*0.9, 2), sensorCrit
	default:
		return fallback.max, fallback.crit
	}
}

func tempStatus(value, max, crit float64) model.HardwareStatus {
	switch {
	case crit <= 0:
		return model.HardwareUnknown
	case value >= crit:
		return model.HardwareCrit
	case value >= max:
		return model.HardwareWarn
	default:
		return model.HardwareGood
	}
}

// sensorCells 逐个判定所有温度传感器，供节点详情的温度卡渲染。
// 与矩阵格共用同一套阈值来源，避免同一个读数在两处显示不同颜色。
func sensorCells(nm *metrics.NodeMetrics, th profileThresholds, peers probePeers) []model.HardwareSensorCell {
	sensors := nm.Temperature.Sensors
	cells := make([]model.HardwareSensorCell, 0, len(sensors))
	for _, s := range sensors {
		class := s.Class()
		limit, status := judgeTemp(nm.NodeName, sensors, s, fallbackFor(class, th), peers)
		cell := model.HardwareSensorCell{
			Label:  sensorLabel(s, class),
			Sensor: s.Sensor,
			Class:  string(class),
			Value:  s.CurrentC,
			Max:    limit.max,
			Crit:   limit.crit,
			Status: status,
		}
		cells = append(cells, cell)
	}
	return cells
}

// fallbackFor 传感器不自报阈值时，按类别取画像表里对应的一档；CPU 与盘之外的没有
func fallbackFor(class metrics.TempSensorClass, th profileThresholds) tempThreshold {
	switch class {
	case metrics.TempClassCPU:
		return th.cpu
	case metrics.TempClassDisk:
		return th.disk
	default:
		return tempThreshold{}
	}
}

// sensorLabel 给传感器起一个人看得懂的名字。
// 磁盘要能区分是哪块盘（nvme_nvme0 → nvme0），其他类用 hwmon 的 chip 可读名。
func sensorLabel(s metrics.TempSensor, class metrics.TempSensorClass) string {
	parts := strings.Split(s.Chip, "_")
	if class == metrics.TempClassDisk {
		for _, p := range parts {
			if strings.HasPrefix(p, "nvme") && len(p) > len("nvme") {
				return p
			}
		}
	}
	if s.ChipName != "" {
		return s.ChipName
	}
	if len(parts) > 0 {
		return parts[len(parts)-1]
	}
	return s.Chip
}

// moreConcerning a 是否比 b 更需要关注：状态更差优先，同档比温度
func moreConcerning(aStatus model.HardwareStatus, aValue float64, bStatus model.HardwareStatus, bValue float64) bool {
	if ra, rb := statusRank(aStatus), statusRank(bStatus); ra != rb {
		return ra > rb
	}
	return aValue > bValue
}

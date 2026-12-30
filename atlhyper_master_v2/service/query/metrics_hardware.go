// metrics_hardware.go 硬件健康判定（GET /api/v2/observe/metrics/hardware）
//
// 每格只看自己的信号：温度超了标温度，磁盘慢了标磁盘。
// 跨信号推理（"空转却高温说明散热坏了"）属于 AIOps，不在这里。
//
// 无传感器 → 该格 nil（前端「无数据」），绝不用零值冒充正常：
// 一个恒显示 0°C 的绿色格子比空白格危险得多。
package query

import (
	"context"
	"math"
	"strings"

	"AtlHyper/atlhyper_master_v2/model"
	"AtlHyper/model_v3/metrics"
)

// GetHardwareHealth 产出硬件健康矩阵 + 速览。
// 快照缺失返回空结果而非错误 —— 集群刚接入时页面显示空表，不该报错。
func (q *OTelQuery) GetHardwareHealth(ctx context.Context, clusterID string) (*model.HardwareHealthResponse, error) {
	resp := &model.HardwareHealthResponse{Rows: []model.HardwareRow{}, Issues: []model.HardwareIssue{}, Machines: machineHardware(nil)}

	otel, err := q.GetOTelSnapshot(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	if otel == nil {
		return resp, nil
	}

	for i := range otel.MetricsNodes {
		resp.Rows = append(resp.Rows, buildHardwareRow(&otel.MetricsNodes[i]))
	}
	resp.Summary, resp.Machines = buildHardwareSummary(otel.MetricsNodes, resp.Rows), machineHardware(otel.Machines)
	resp.Issues, resp.Checks = hardwareIssues(resp.Rows)
	return resp, nil
}

// buildHardwareRow 判定单节点的每一格
func buildHardwareRow(nm *metrics.NodeMetrics) model.HardwareRow {
	profile := nm.HardwareProfile
	if profile == "" {
		profile = metrics.ProfileUnknown
	}
	th := thresholdsFor(profile)

	// Agent 声明采集失败的 section → 对应格子置 nil，前端渲染灰色占位。
	// 没有这层判断时零值会被做成绿色的 0.0%（2026-08-29 压测缺陷 ①：
	// 用户据此误判「树莓派宕机了」，实际数据全在、只是查询超时）。
	un := unavailableSections(nm)

	row := model.HardwareRow{
		NodeName:     nm.NodeName,
		NodeIP:       nm.NodeIP,
		Uptime:       nm.Uptime,
		Kernel:       nm.Kernel,
		Profile:      string(profile),
		ProfileLabel: th.label,
		Sensors:      sensorCells(nm.Temperature.Sensors, th),
	}
	if nm.HasRates(metrics.SectionCPU) {
		row.CPUUsage = usageCell(nm.CPU.UsagePct)
	}
	if !un[metrics.SectionCPU] {
		row.CPUFreq = freqCell(nm.CPU)
	}
	if !un[metrics.SectionMemory] {
		row.MemUsage = usageCell(nm.Memory.UsagePct)
	}
	if !un[metrics.SectionDisks] {
		// 「这台机器的盘满没满」看主磁盘；没有可用的盘 → 无数据，不当成 0%
		if d := nm.GetPrimaryDisk(); d != nil {
			row.DiskUsage = usageCell(diskFullnessPct(d))
		}
		row.DiskAwait = awaitCell(nm.Disks)
	}
	if !un[metrics.SectionTemperature] {
		row.CPUTemp = tempCell(nm.Temperature.Sensors, metrics.TempClassCPU, th.cpu)
		row.DiskTemp = tempCell(nm.Temperature.Sensors, metrics.TempClassDisk, th.disk)
		row.OtherTemp = tempCell(nm.Temperature.Sensors, metrics.TempClassOther, th.other)
	}
	if !un[metrics.SectionHardware] {
		row.Undervolt = undervoltCell(nm.Hardware)
		row.Fan = fanCell(nm.Hardware, row.CPUTemp)
	}
	// overall 覆盖矩阵里出现的每一列 —— 表里看得到 CPU 100%，overall 就不能是 good
	row.Overall = worstStatus(
		statusOf(row.CPUUsage), statusOf(row.MemUsage), statusOf(row.DiskUsage),
		statusOf(row.CPUTemp), statusOf(row.DiskTemp), statusOf(row.OtherTemp),
		statusOf(row.Undervolt), statusOf(row.Fan), statusOf(row.CPUFreq), statusOf(row.DiskAwait),
	)
	return row
}

// usageCell 资源使用率格。零值也照常返回 —— 使用率 0% 是真实读数，
// 与「没有这个传感器」不同，不能都用 nil 表达。
func usageCell(pct float64) *model.HardwareUsageCell {
	v := hwRound(pct, 1)
	return &model.HardwareUsageCell{Value: v, Status: model.ResourceLevel(v)}
}

// tempCell 取某一类传感器里最需要关注的一个成格：先按状态取最差，同档再取最热。
// 该类没有传感器 → nil。
//
// 不能只取最热：同一类里各传感器的健康线可以相差 30°C 以上（机械盘 50 / NVMe 84），
// 55°C 已超线的机械盘会藏在 58°C 仍正常的 NVMe 后面，格子和 overall 一起显示绿色。
//
// 一块 NVMe 只看整盘的那一个（wholeDisk）：盘里各点报几个、热多少由型号决定，也不报自己的上限，几台放在一起比不出什么。
func tempCell(sensors []metrics.TempSensor, class metrics.TempSensorClass, fallback tempThreshold) *model.HardwareTempCell {
	var pick *model.HardwareTempCell
	for i := range sensors {
		s := sensors[i]
		if s.Class() != class {
			continue
		}
		if whole := wholeDisk(sensors, s); whole != nil && whole.Sensor != s.Sensor {
			continue
		}
		max, crit := resolveTempLimits(s.MaxC, s.CritC, fallback)
		cell := &model.HardwareTempCell{
			Value:  s.CurrentC,
			Max:    max,
			Crit:   crit,
			Label:  sensorLabel(s, class),
			Status: tempStatus(s.CurrentC, max, crit),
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

// moreConcerning a 是否比 b 更需要关注：状态更差优先，同档比温度
func moreConcerning(aStatus model.HardwareStatus, aValue float64, bStatus model.HardwareStatus, bValue float64) bool {
	if ra, rb := statusRank(aStatus), statusRank(bStatus); ra != rb {
		return ra > rb
	}
	return aValue > bValue
}

func statusRank(s model.HardwareStatus) int {
	switch s {
	case model.HardwareCrit:
		return 2
	case model.HardwareWarn:
		return 1
	default:
		return 0
	}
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
func sensorCells(sensors []metrics.TempSensor, th profileThresholds) []model.HardwareSensorCell {
	cells := make([]model.HardwareSensorCell, 0, len(sensors))
	for _, s := range sensors {
		class := s.Class()
		max, crit := resolveTempLimits(s.MaxC, s.CritC, fallbackFor(class, th))
		if whole := wholeDisk(sensors, s); whole != nil && s.MaxC <= 0 && s.CritC <= 0 { // 盘里的点没有自己的上限，用整盘的
			max, crit = resolveTempLimits(whole.MaxC, whole.CritC, fallbackFor(class, th))
		}
		cell := model.HardwareSensorCell{
			Label:  sensorLabel(s, class),
			Sensor: s.Sensor,
			Class:  string(class),
			Value:  s.CurrentC,
			Max:    max,
			Crit:   crit,
			Status: tempStatus(s.CurrentC, max, crit),
		}
		cells = append(cells, cell)
	}
	return cells
}

// fallbackFor 传感器不自报阈值时，按类别取画像表里对应的一档
func fallbackFor(class metrics.TempSensorClass, th profileThresholds) tempThreshold {
	switch class {
	case metrics.TempClassCPU:
		return th.cpu
	case metrics.TempClassDisk:
		return th.disk
	default:
		return th.other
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

// undervoltCell 欠压是硬件级危险（供电不足会静默损坏 SD 卡 / SSD），直接 crit
func undervoltCell(hw *metrics.NodeHardware) *model.HardwareUndervoltCell {
	if hw == nil || hw.UndervoltAlarm == nil {
		return nil
	}
	cell := &model.HardwareUndervoltCell{Alarm: *hw.UndervoltAlarm, Status: model.HardwareGood}
	if cell.Alarm {
		cell.Status = model.HardwareCrit
	}
	return cell
}

// fanCell 只统计真正的风扇（hwmon 转速传感器 / pwm-fan 类 cooling device）。
// x86 的 Processor / intel_powerclamp cooling device 是频率限制器，不是风扇，不进这格。
func fanCell(hw *metrics.NodeHardware, cpuTemp *model.HardwareTempCell) *model.HardwareFanCell {
	if hw == nil {
		return nil
	}
	cell := &model.HardwareFanCell{Status: model.HardwareGood}
	found := false

	if len(hw.Fans) > 0 {
		rpm := hw.Fans[0].RPM
		cell.RPM = &rpm
		found = true
	}
	for _, c := range hw.Cooling {
		if !isFanCooling(c.Type) {
			continue
		}
		cell.State, cell.MaxState = c.CurState, c.MaxState
		found = true
		break
	}
	if !found {
		return nil
	}

	// 风扇停转本身不是故障（低温时就该停）；温度已经超线还不转才是
	if cell.RPM != nil && *cell.RPM == 0 && cpuTemp != nil && cpuTemp.Status != model.HardwareGood {
		cell.Status = model.HardwareWarn
	}
	return cell
}

func isFanCooling(t string) bool {
	lower := strings.ToLower(t)
	return strings.Contains(lower, "fan")
}

// freqCell 热降频判定：频率明显低于标称 且 节点确实在忙。
// 只看频率会把省电空转误报成降频，所以要带上本节点自己的 CPU 使用率
// —— 这是单一信号内部的限定条件，不是跨信号关联。
func freqCell(cpu metrics.NodeCPU) *model.HardwareFreqCell {
	if len(cpu.FreqHz) == 0 || cpu.FreqMaxHz <= 0 {
		return nil
	}
	var sum float64
	for _, f := range cpu.FreqHz {
		sum += f
	}
	current := sum / float64(len(cpu.FreqHz))

	cell := &model.HardwareFreqCell{
		CurrentGHz: hwRound(current/1e9, 2),
		MaxGHz:     hwRound(cpu.FreqMaxHz/1e9, 2),
		RatioPct:   hwRound(current/cpu.FreqMaxHz*100, 1),
		Status:     model.HardwareGood,
	}
	if cell.RatioPct < throttleRatioPct && cpu.UsagePct > throttleBusyPct {
		cell.Status = model.HardwareWarn
	}
	return cell
}

// awaitCell 取该节点最慢的块设备（读写取较大者）
func awaitCell(disks []metrics.NodeDisk) *model.HardwareAwaitCell {
	var worst *model.HardwareAwaitCell
	for _, d := range disks {
		v := math.Max(d.AwaitReadMs, d.AwaitWriteMs)
		if v <= 0 {
			continue
		}
		if worst == nil || v > worst.ValueMs {
			worst = &model.HardwareAwaitCell{ValueMs: v, Device: d.Device}
		}
	}
	if worst == nil {
		return nil
	}
	switch {
	case worst.ValueMs >= diskAwaitCritMs:
		worst.Status = model.HardwareCrit
	case worst.ValueMs >= diskAwaitWarnMs:
		worst.Status = model.HardwareWarn
	default:
		worst.Status = model.HardwareGood
	}
	return worst
}

// buildHardwareSummary 速览 tile：全集群最需关注的温度点、欠压 / 降频节点数、最慢的盘
func buildHardwareSummary(nodes []metrics.NodeMetrics, rows []model.HardwareRow) model.HardwareSummary {
	var s model.HardwareSummary
	for i := range rows {
		row := rows[i]
		if row.CPUTemp != nil {
			s.MaxTemp = pickMaxTemp(s.MaxTemp, row.CPUTemp, row.NodeName)
		}
		if row.OtherTemp != nil {
			s.MaxTemp = pickMaxTemp(s.MaxTemp, row.OtherTemp, row.NodeName)
		}
		if row.DiskTemp != nil {
			s.MaxTemp = pickMaxTemp(s.MaxTemp, row.DiskTemp, row.NodeName)
			s.MaxDiskTemp = pickMaxTemp(s.MaxDiskTemp, row.DiskTemp, row.NodeName)
		}
		if row.Undervolt != nil && row.Undervolt.Alarm {
			s.UndervoltNodes++
		}
		if row.CPUFreq != nil && row.CPUFreq.Status != model.HardwareGood {
			s.ThrottledNodes++
		}
		if row.Overall == model.HardwareWarn || row.Overall == model.HardwareCrit {
			s.WarningNodes++
		}
		if row.DiskAwait != nil {
			if s.MaxDiskAwait == nil || row.DiskAwait.ValueMs > s.MaxDiskAwait.ValueMs {
				s.MaxDiskAwait = &model.HardwareMaxAwait{
					ValueMs:  row.DiskAwait.ValueMs,
					NodeName: row.NodeName,
					Device:   row.DiskAwait.Device,
					Status:   row.DiskAwait.Status,
				}
			}
		}
	}
	return s
}

// pickMaxTemp 速览 tile 跨节点、跨类别取最需要关注的温度点（规则同 tempCell：先最差、同档最热）
func pickMaxTemp(cur *model.HardwareMaxTemp, cell *model.HardwareTempCell, node string) *model.HardwareMaxTemp {
	if cur != nil && !moreConcerning(cell.Status, cell.Value, cur.Status, cur.Value) {
		return cur
	}
	return &model.HardwareMaxTemp{
		Value:    cell.Value,
		NodeName: node,
		Sensor:   cell.Label,
		Status:   cell.Status,
	}
}

// statusOf 取任意格的状态；nil（无数据）视为 good —— 缺传感器不是故障
func statusOf(cell interface{}) model.HardwareStatus {
	switch c := cell.(type) {
	case *model.HardwareUsageCell:
		if c != nil {
			return c.Status
		}
	case *model.HardwareTempCell:
		if c != nil {
			return c.Status
		}
	case *model.HardwareUndervoltCell:
		if c != nil {
			return c.Status
		}
	case *model.HardwareFanCell:
		if c != nil {
			return c.Status
		}
	case *model.HardwareFreqCell:
		if c != nil {
			return c.Status
		}
	case *model.HardwareAwaitCell:
		if c != nil {
			return c.Status
		}
	}
	return model.HardwareGood
}

func worstStatus(list ...model.HardwareStatus) model.HardwareStatus {
	worst := model.HardwareGood
	for _, s := range list {
		if s == model.HardwareCrit {
			return model.HardwareCrit
		}
		if s == model.HardwareWarn {
			worst = model.HardwareWarn
		}
	}
	return worst
}

// hwRound 保留小数位（Master 侧只此一处需要，不引第三方库）
func hwRound(v float64, decimals int) float64 {
	p := math.Pow(10, float64(decimals))
	return math.Round(v*p) / p
}

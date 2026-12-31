package diskhealth

import "github.com/anatol/smart.go"

const (
	nvmeUnitBytes = 1000 * 512 // 规范：读写按一千个 512 字节记
	zeroCelsius   = 273        // 规范里的温度是开氏
)

// NVMe 健康那一页里 Critical Warning 的各位
var nvmeWarnings = []struct {
	bit  uint8
	what Failure
}{{1 << 0, SpareLow}, {1 << 2, Unreliable}, {1 << 3, ReadOnly}} // 第 1 位是太热，看温度；第 4 位是掉电保护的电容，不是盘

func nvmeHealth(log *smart.NvmeSMARTLog) (*Health, Reason) {
	if log.Temperature == 0 && log.AvailSpare == 0 && log.PercentUsed == 0 && log.DataUnitsWritten.Val == [2]uint64{} {
		return nil, Refused // 云上的盘会答一整页零：真的盘备用块与温度总有一个不是零
	}
	h := &Health{
		EnduranceUsed: percent(uint64(log.PercentUsed)), SpareLeft: percent(uint64(log.AvailSpare)), SpareLimit: percent(uint64(log.SpareThresh)),
		BytesWritten: times(&log.DataUnitsWritten.Val[0], nvmeUnitBytes), BytesRead: times(&log.DataUnitsRead.Val[0], nvmeUnitBytes),
		PowerOnHours: &log.PowerOnHours.Val[0], Uncorrectable: &log.MediaErrors.Val[0],
		Celsius: celsius(int(log.Temperature) - zeroCelsius),
	}
	for _, warning := range nvmeWarnings {
		if log.CritWarning&warning.bit != 0 {
			h.Failing = append(h.Failing, warning.what)
		}
	}
	return h, ""
}

package mac

import (
	"regexp"
	"strings"
)

// Apple 芯片上有几十个传感器，名字随芯片变：M1 的处理器是 pACC / eACC / SOC MTR Temp Sensor…，之后的是 PMU tdie…；闪存是 NAND …
var (
	dieSensor   = regexp.MustCompile(`(tdie|ACC MTR Temp|SOC MTR Temp)`)
	flashSensor = "NAND"
)

// 摄氏度在这之外的是传感器没有在给数
const coldest, hottest = 0, 150

// thermal 处理器与闪存各留最热的一个，写成 Linux 上那两种芯片的名字：温度的查询按它分是处理器还是盘
func (r reading) thermal(out reading) {
	found := map[string]float64{}
	for _, m := range r["node_thermal_temperature_celsius"].GetMetric() {
		sensor, celsius := label(m, "sensor"), m.GetGauge().GetValue()
		if celsius <= coldest || celsius >= hottest {
			continue
		}
		switch {
		case dieSensor.MatchString(sensor):
			found["cpu_thermal"] = max(found["cpu_thermal"], celsius)
		case strings.HasPrefix(sensor, flashSensor):
			found["nvme"] = max(found["nvme"], celsius)
		}
	}
	for chip, celsius := range found {
		out.gauge("node_hwmon_temp_celsius", celsius, "chip", chip, "sensor", "temp1")
		out.gauge("node_hwmon_chip_names", 1, "chip", chip, "chip_name", chip)
	}
}

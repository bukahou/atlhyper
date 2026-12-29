package source

import (
	"strconv"

	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/notifier/alert"
)

// withSilentMachines 机器没有声音了：领头的是哪一台，几台一起时有几台、是不是全部（标题按它写）
func withSilentMachines(details map[string]string, d *aiops.DetectorTrigger) {
	details[alert.DetailMachine] = d.Target
	if d.Silent == nil || d.Silent.Count < 2 {
		return
	}
	details[alert.DetailMachineCount] = strconv.Itoa(d.Silent.Count)
	if d.Silent.All {
		details[alert.DetailMachineAll] = "1"
	}
}

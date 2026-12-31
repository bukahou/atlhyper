package nodemetrics

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	dto "github.com/prometheus/client_model/go"

	"AtlHyper/model_v3/metrics"
)

// 只有外面的机器用到的

const (
	labelDevice = "device"
	// kernelRootName 有的内核（没有用 initramfs 起来的）把根分区只叫 /dev/root，读写却记在真的设备名上：换成真的，两边才对得上
	kernelRootName = "/dev/root"
)

// rootDevice 根分区真的设备名：挂载表里写着它的编号；认不出时照原样
func rootDevice(paths Paths) string {
	table, _ := os.ReadFile(filepath.Join(paths.Proc, "self", "mountinfo"))
	number := ""
	for line := range strings.Lines(string(table)) {
		if fields := strings.Fields(line); len(fields) > 4 && fields[4] == "/" { // 后挂的盖住先挂的
			number = fields[2]
		}
	}
	if number == "" {
		return kernelRootName
	}
	target, err := os.Readlink(filepath.Join(paths.Sys, "dev", "block", number))
	if err != nil {
		return kernelRootName
	}
	return "/dev/" + filepath.Base(target)
}

// TimersRead 上一次有没有问到 systemd 的定时器
type TimersRead int32

const (
	TimersNotAsked TimersRead = iota // 还没有问过
	TimersReadOK
	TimersUnreadable // 系统总线不让问
)

var timers atomic.Int32

// Timers 上一次读脚本时，systemd 的定时器问到了没有
func Timers() TimersRead { return TimersRead(timers.Load()) }

// noteTimers 库每次都另给一条「哪一项读成了没有」
func noteTimers(families []*dto.MetricFamily) {
	for _, family := range families {
		if family.GetName() == metrics.MetricTimerLastTrigger {
			var names []string
			for _, m := range family.Metric {
				names = append(names, labelValue(m, "name"))
			}
			noteTimed(names)
		}
		if family.GetName() != "node_scrape_collector_success" {
			continue
		}
		for _, m := range family.Metric {
			if labelValue(m, "collector") != "systemd" {
				continue
			}
			if m.GetGauge().GetValue() == 1 {
				timers.Store(int32(TimersReadOK))
			} else {
				timers.Store(int32(TimersUnreadable))
			}
		}
	}
}

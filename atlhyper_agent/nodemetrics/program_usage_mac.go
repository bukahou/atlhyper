package nodemetrics

import (
	"bytes"
	"context"
	"fmt"
	"os/exec"
	"sync/atomic"
	"time"

	dto "github.com/prometheus/client_model/go"

	"AtlHyper/atlhyper_agent/nodemetrics/programs"
)

// macWhole 读指标的那一半上一次读到的整台 Mac；同一拍里它在前面
var macWhole atomic.Pointer[programs.MacWhole]

func openMacPrograms() *programs.MacReader {
	return programs.OpenMac(listMacProcesses, func() (programs.MacWhole, bool) {
		if whole := macWhole.Load(); whole != nil {
			return *whole, true
		}
		return programs.MacWhole{}, false
	})
}

// listMacProcesses ps 自己带着看得到别的用户的进程的权限（setuid），不要另给
func listMacProcesses() ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	run := exec.CommandContext(ctx, programs.MacList[0], programs.MacList[1:]...)
	var said bytes.Buffer
	run.Env, run.Stderr = []string{"LC_ALL=C"}, &said
	out, err := run.Output()
	if err != nil {
		return nil, fmt.Errorf("列 Mac 上的进程：%w：%s", err, bytes.TrimSpace(said.Bytes()))
	}
	return out, nil
}

// noteMacWhole 从已经换成 Linux 那一套名字的指标里取
func noteMacWhole(families []*dto.MetricFamily) {
	whole, cores := programs.MacWhole{}, map[string]bool{}
	total, available := 0.0, 0.0
	for _, family := range families {
		for _, one := range family.GetMetric() {
			switch family.GetName() {
			case "node_memory_MemTotal_bytes":
				total = one.GetGauge().GetValue()
			case "node_memory_MemAvailable_bytes":
				available = one.GetGauge().GetValue()
			case "node_cpu_seconds_total":
				labels := map[string]string{}
				for _, l := range one.GetLabel() {
					labels[l.GetName()] = l.GetValue()
				}
				if cores[labels["cpu"]] = true; labels["mode"] != "idle" {
					whole.Busy += one.GetCounter().GetValue()
				}
			}
		}
	}
	if whole.Cores, whole.Memory = len(cores), total-available; whole.Cores > 0 && whole.Memory > 0 {
		macWhole.Store(&whole)
	}
}

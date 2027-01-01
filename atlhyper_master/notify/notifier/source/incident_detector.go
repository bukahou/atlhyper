package source

import (
	"strconv"

	"AtlHyper/atlhyper_master/notify/notifier/alert"
	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
)

// withDetector 自带检测开立的事件：记下哪一项、哪个域名（标题按它写）与这一次的值（关闭类不写，保留上一次的）
func withDetector(details map[string]string, transition aiops.IncidentTransition, d *aiops.DetectorTrigger) {
	if d.Key == aiops.DetectorMachineSilent {
		withSilentMachines(details, d)
		return
	}
	if m := d.MiddlewareOf(); m != nil {
		details[alert.DetailMiddleware] = m.Label
		if len(m.Findings) > 0 {
			details[alert.DetailMiddlewareProblem] = m.Findings[0].Code
		}
		return
	}
	if h := d.HardwareOf(); h != nil {
		details[alert.DetailHardwareHost] = h.Host
		if len(h.Findings) > 0 {
			f := h.Findings[0]
			details[alert.DetailHardwarePart], details[alert.DetailHardwareName], details[alert.DetailHardwareProblem] = f.Part, f.Name, f.Code
		}
		return
	}
	if aiops.IsMachineItemDetector(d.Key) {
		withMachineItem(details, d)
		return
	}
	details[alert.DetailProbeHost] = d.Target
	closing := transition.Kind == aiops.TransitionRecoveryStarted || transition.Kind == aiops.TransitionClosed || transition.Kind == aiops.TransitionClosedStale
	if model.DetectorKey(d.Key) == model.DetectorCertExpiring {
		details[alert.DetailProbeCheck] = alert.ProbeCheckCertExpiring
		if !closing {
			details[alert.DetailCertDaysLeft] = strconv.Itoa(d.Value)
		}
		return
	}
	details[alert.DetailProbeCheck] = alert.ProbeCheckUnreachable
	if !closing {
		details[alert.DetailProbeFailures] = strconv.Itoa(d.Value)
	}
}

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

// withMachineItem 机器上的一样东西：哪台机器、哪一个；脚本失败了的写退出码（标题按它写）
func withMachineItem(details map[string]string, d *aiops.DetectorTrigger) {
	machine, item := aiops.SplitMachineItem(d.Target)
	if v := d.DiskOf(); v != nil {
		details[alert.DetailDiskHost], details[alert.DetailDiskMount] = v.Host, v.Mount
		return
	}
	if d.ContainerOf() != nil {
		details[alert.DetailStoppedOn], details[alert.DetailStoppedContainer] = machine, item
		return
	}
	details[alert.DetailScriptCheck], details[alert.DetailScriptMachine], details[alert.DetailScript] = d.Key, machine, aiops.ScriptLabel(item)
	if d.Script != nil && d.Script.ExitCode != nil {
		details[alert.DetailScriptExit] = strconv.Itoa(*d.Script.ExitCode)
	}
}

package alertcond

import (
	"time"

	"AtlHyper/atlhyper_master/shared/aiops"
	"AtlHyper/atlhyper_master/shared/model"
	"AtlHyper/atlhyper_master/shared/severity"
)

// 自带检测「机器没有声音了」：不在 K8s 里的机器满一段时间没有数据就开事件，与另外两项自带检测同一个推进函数。
// 满没满时间、几台算不算一起由 machines 包判；这里每一起一条，主体是领头的那一台

// metricMachineSilent 证据里写的指标
const metricMachineSilent = "machine.silent"

// machineBackHold 又有数据之后多久算恢复：一批到了就说明它回来了，留一会儿免得刚回来又断
const machineBackHold = time.Minute

var machineSpec = builtinSpec{key: model.DetectorMachineSilent, metric: metricMachineSilent, severity: severity.High, outside: true}

// machineSpecs 说一台机器、它上面一样东西的几项，与说一套中间件的
var machineSpecs = []builtinSpec{machineSpec, scriptFailedSpec, scriptLateSpec, containerStoppedSpec, diskFillingSpec, hardwareSpec, middlewareSpec}

// MachineSource 外面的机器现在的事（machines.Service 满足）
type MachineSource interface {
	// SilentMachines 现在没有声音的几起
	SilentMachines() []aiops.MachineSilence
	MachineItemSource
}

// SetMachines 接上不在 K8s 里的机器；没接上时不判
func (s *Service) SetMachines(m MachineSource) { s.machines = m }

// silentMachines 这一轮要判的：现在没有声音的几起（开关开着时）∪ 还有进度的
func (s *Service) silentMachines(out map[string]builtinItem) {
	if s.gate == nil || s.machines == nil {
		return
	}
	silent := map[string]*aiops.MachineSilence{}
	for _, one := range s.machines.SilentMachines() {
		silent[builtinID(string(machineSpec.key), one.ClusterID, one.Lead)] = &one
	}
	if s.gate.Enabled(machineSpec.key) {
		for id, one := range silent {
			out[id] = builtinItem{spec: machineSpec, clusterID: one.ClusterID, host: one.Lead, routed: true, silent: one}
		}
	}
	for id, st := range s.states {
		if st.detector != nil && st.detector.Key == string(machineSpec.key) {
			out[id] = builtinItem{spec: machineSpec, clusterID: st.clusterID, host: st.detector.Target, routed: true, silent: silent[id]}
		}
	}
}

// machineVerdict 这一起还有几台没有声音；都回来了、拿掉了、标成平时会关机了的就是没有过线
func machineVerdict(it builtinItem) verdict {
	r := reading{entityKey: aiops.MachineEntityKey(it.host), kind: aiops.EntityMachine, name: it.host}
	v := verdict{has: true, matched: 1, subjectKey: r.entityKey}
	if it.silent != nil {
		r.value, r.failing, r.failingSince = float64(it.silent.Count), true, it.silent.Since
		v.breached = []reading{r}
	}
	v.worst = r
	return v
}

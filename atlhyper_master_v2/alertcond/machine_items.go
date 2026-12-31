package alertcond

import (
	"AtlHyper/atlhyper_master_v2/aiops"
	"AtlHyper/atlhyper_master_v2/aiops/severity"
	"AtlHyper/atlhyper_master_v2/model"
)

// 自带检测「脚本失败了」「脚本没按时跑」「容器停了」「盘快满了」：说的是一台机器上的一样东西；「盘或内存要坏了」说的是一台机器；「数据库、缓存出问题」说的是集群里的一套中间件。
// 各开各的事件。有没有事由 machines 包、盘满不满由 capacity 包、坏没坏由 hosthealth 包、中间件由 middlewaretroubles 包判，
// 这里与别的自带检测同一个推进函数

const (
	metricScriptFailed     = "machine.script_failed"
	metricScriptLate       = "machine.script_late"
	metricContainerStopped = "machine.container_stopped"
	metricDiskFilling      = "disk.filling"
	metricMiddleware       = "middleware.trouble"
	metricHardware         = "hardware.failing"
)

var (
	scriptFailedSpec = builtinSpec{key: model.DetectorScriptFailed, metric: metricScriptFailed, severity: severity.Medium, outside: true}
	scriptLateSpec   = builtinSpec{key: model.DetectorScriptLate, metric: metricScriptLate, severity: severity.Medium, outside: true}

	containerStoppedSpec = builtinSpec{key: model.DetectorContainerStopped, metric: metricContainerStopped, severity: severity.Medium, outside: true}
	diskFillingSpec      = builtinSpec{key: model.DetectorDiskFilling, metric: metricDiskFilling, severity: severity.Medium, outside: true}
	hardwareSpec         = builtinSpec{key: model.DetectorHardwareFailing, metric: metricHardware, severity: severity.Medium, outside: true}
	middlewareSpec       = builtinSpec{key: model.DetectorMiddlewareTrouble, metric: metricMiddleware, severity: severity.Medium, outside: true}
)

// MachineItemSource 机器上的东西现在的事
type MachineItemSource interface {
	// MachineTroubles 现在有的
	MachineTroubles() MachineTroubles
}

// MachineTroubles 一轮里看到的
type MachineTroubles interface {
	All() []aiops.MachineTrouble
	// Over 之前有、现在不在 All 里的那一件为什么没有了（空 = 好了）；现在说不出它怎样时 known 为假
	Over(detector, clusterID, target string) (over string, known bool)
}

// DiskSource 各台节点与机器的盘现在的事（capacity.Service 满足）
type DiskSource interface {
	// DiskTroubles 现在快满了的。told 说一块盘（DiskTarget）是不是已经说过、还没有好：挂载点变了时接着用原来的名字，好得多了才算好
	DiskTroubles(told func(clusterID, target string) bool) MachineTroubles
}

// MiddlewareSource 各套数据库、缓存现在的事（middlewaretroubles.Watcher 满足）
type MiddlewareSource interface {
	MiddlewareTroubles() MachineTroubles
}

// HardwareSource 各台节点与机器的盘、软 RAID、ZFS、内存现在的事（hosthealth.Book 满足）
type HardwareSource interface {
	HardwareTroubles() MachineTroubles
}

// SetHardware 接上各台的盘与内存；没接上时不判
func (s *Service) SetHardware(h HardwareSource) { s.hardware = h }

// SetMiddleware 接上各套数据库、缓存；没接上时不判
func (s *Service) SetMiddleware(m MiddlewareSource) { s.middleware = m }

// SetDisks 接上各块盘；没接上时不判
func (s *Service) SetDisks(d DiskSource) { s.disks = d }

// machineItem 机器上的一样东西这一轮怎样
type machineItem struct {
	now   *aiops.MachineTrouble // 没有事为 nil
	kind  string                // 主体的类型
	over  string
	known bool
}

// machineItems 这一轮要判的：现在有的事（开关开着时）∪ 还有进度的
func (s *Service) machineItems(out map[string]builtinItem) {
	if s.gate == nil {
		return
	}
	if s.machines != nil {
		s.itemsOf(s.machines.MachineTroubles(), func(detector string) bool {
			return detector != aiops.DetectorDiskFilling && detector != aiops.DetectorHardwareFailing && detector != aiops.DetectorMiddlewareTrouble
		}, out)
	}
	if s.hardware != nil {
		s.itemsOf(s.hardware.HardwareTroubles(), func(detector string) bool { return detector == aiops.DetectorHardwareFailing }, out)
	}
	if s.middleware != nil {
		s.itemsOf(s.middleware.MiddlewareTroubles(), func(detector string) bool { return detector == aiops.DetectorMiddlewareTrouble }, out)
	}
	if s.disks != nil {
		s.itemsOf(s.disks.DiskTroubles(func(clusterID, target string) bool {
			return s.states[builtinID(aiops.DetectorDiskFilling, clusterID, target)] != nil
		}), func(detector string) bool { return detector == aiops.DetectorDiskFilling }, out)
	}
}

// itemsOf 一处给的这一轮；about 说一项检测归不归它看
func (s *Service) itemsOf(round MachineTroubles, about func(detector string) bool, out map[string]builtinItem) {
	for _, t := range round.All() {
		spec, ok := specOf(t.Detector)
		if !ok {
			continue
		}
		id := builtinID(t.Detector, t.ClusterID, t.Target)
		if s.gate.Enabled(spec.key) || s.states[id] != nil {
			out[id] = builtinItem{spec: spec, clusterID: t.ClusterID, host: t.Target, routed: true, item: &machineItem{now: &t, kind: t.Kind, known: true}}
		}
	}
	for id, st := range s.states {
		if _, judged := out[id]; judged || st.detector == nil || !aiops.IsItemDetector(st.detector.Key) || !about(st.detector.Key) {
			continue
		}
		spec, _ := specOf(st.detector.Key)
		over, known := round.Over(st.detector.Key, st.clusterID, st.detector.Target)
		out[id] = builtinItem{spec: spec, clusterID: st.clusterID, host: st.detector.Target, routed: true,
			item: &machineItem{kind: aiops.MachineItemKind(st.detector.Key), over: over, known: known}}
	}
}

// verdict 现在说不出它怎样的没有读数：不开新的，已经开了的也不当成好了
func (m *machineItem) verdict(target string) verdict {
	if !m.known {
		return verdict{}
	}
	r := reading{entityKey: aiops.ItemEntityKey(m.kind, target), kind: m.kind, name: target}
	v := verdict{has: true, matched: 1, subjectKey: r.entityKey}
	if m.now != nil {
		r.value, r.failing, r.failingSince = float64(m.now.Value), true, m.now.Since
		v.breached = []reading{r}
	}
	v.worst = r
	return v
}

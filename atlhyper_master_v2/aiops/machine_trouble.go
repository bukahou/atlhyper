package aiops

import (
	"strings"
	"time"
)

// 自带检测「脚本失败了」「脚本没按时跑」「容器停了」：外面的机器上的一样东西。机器自己没有声音了见 machine_silence.go

// 与 model.DetectorKey 里的同一个值（model 引用本包，这里引不了它）
const (
	DetectorScriptFailed = "machine_script_failed"
	DetectorScriptLate   = "machine_script_late"
	// DetectorContainerStopped 外面的机器上的 Docker 容器停了、没有再起来
	DetectorContainerStopped = "machine_container_stopped"
)

// 主体键里的类型：外面的机器上的一个脚本、一个容器
const (
	EntityMachineScript    = "machine_script"
	EntityMachineContainer = "machine_container"
)

// MachineItemName 机器上的一样东西怎么叫：「机器/名字」。它不属于哪个命名空间，⛔ 不把机器名放在命名空间的位置：
// 按命名空间定的静默、路由会当成集群里那个同名的命名空间
func MachineItemName(machine, item string) string { return machine + "/" + item }

// SplitMachineItem 拆成机器与那一样东西；机器的名字里没有斜杠
func SplitMachineItem(name string) (machine, item string) {
	machine, item, _ = strings.Cut(name, "/")
	return machine, item
}

// ScriptItem 一个脚本在它那台机器上怎么叫：定时器带 .timer；cron 的不是 root 跑的带上用户，两个用户可以有同名的
func ScriptItem(name, user string, timer bool) string {
	switch {
	case timer:
		return name + ".timer"
	case user != "" && user != "root":
		return name + "@" + user
	}
	return name
}

// IsMachineItemDetector 这一项检测说的是一台机器上的一样东西：触发它的 Target 是 MachineItemName。盘的可以是集群里的节点，别的都是外面的机器
func IsMachineItemDetector(key string) bool {
	return key == DetectorScriptFailed || key == DetectorScriptLate || key == DetectorContainerStopped || key == DetectorDiskFilling
}

// IsMachineDetector 这一项检测说的是一台机器，或它上面的一样东西
func IsMachineDetector(key string) bool {
	return key == DetectorMachineSilent || key == DetectorHardwareFailing || IsMachineItemDetector(key)
}

// MachineItemKind 这一项检测说的那样东西的类型（主体键里的）
func MachineItemKind(detector string) string {
	switch detector {
	case DetectorContainerStopped:
		return EntityMachineContainer
	case DetectorDiskFilling:
		return EntityNodeDisk
	case DetectorMiddlewareTrouble:
		return EntityMiddleware
	case DetectorHardwareFailing:
		return EntityNodeHardware
	}
	return EntityMachineScript
}

// ScriptLabel 给人看的名字：定时器的不带 .timer
func ScriptLabel(item string) string { return strings.TrimSuffix(item, ".timer") }

// ScriptTrouble 是哪个脚本、怎样了
type ScriptTrouble struct {
	Machine string `json:"machine"`
	Script  string `json:"script"` // ScriptItem
	// Since 失败的：连着失败的头一次什么时候开始的；没按时跑的：该跑的时刻
	Since  time.Time `json:"since"`
	LastAt time.Time `json:"lastAt"` // 最近一次什么时候开始
	// ExitCode、Seconds 最近一次的退出码、用了多久，UsualSeconds 平时成功的用多久：systemd 定时器的都没有
	ExitCode     *int   `json:"exitCode,omitempty"`
	Seconds      *int64 `json:"seconds,omitempty"`
	UsualSeconds *int64 `json:"usualSeconds,omitempty"`
	// Failures、Runs 最近跑完的 Runs 次里失败了几次
	Failures int `json:"failures,omitempty"`
	Runs     int `json:"runs,omitempty"`
	// EverySeconds 平时隔多久跑一次；没按时跑的才有
	EverySeconds int64 `json:"everySeconds,omitempty"`
	// Over 不是因为跑好了才结束的：ItemOver*
	Over string `json:"over,omitempty"`
}

// 机器上的一样东西的事不是因为它好了才结束的
const (
	ItemOverQuiet = "quiet" // 有人让它不提醒
	ItemOverGone  = "gone"  // 机器上没有它了；定时器停了
)

// ContainerTrouble 是哪个容器、什么时候停的
type ContainerTrouble struct {
	Machine   string    `json:"machine"`
	Container string    `json:"container"`
	Image     string    `json:"image,omitempty"`
	Since     time.Time `json:"since"`                // 什么时候停的
	RanFor    int64     `json:"ranSeconds,omitempty"` // 停下来之前一直开了多久
	Over      string    `json:"over,omitempty"`       // 不是因为又跑起来了才结束的：ItemOver*
}

// In 里面的时刻换到 loc
func (c *ContainerTrouble) In(loc *time.Location) *ContainerTrouble {
	if c == nil {
		return nil
	}
	out := *c
	if !out.Since.IsZero() {
		out.Since = out.Since.In(loc)
	}
	return &out
}

// In 里面的时刻换到 loc
func (s *ScriptTrouble) In(loc *time.Location) *ScriptTrouble {
	if s == nil {
		return nil
	}
	out := *s
	for _, at := range []*time.Time{&out.Since, &out.LastAt} {
		if !at.IsZero() {
			*at = at.In(loc)
		}
	}
	return &out
}

// ScriptOf 说的是脚本时给出是哪一个、怎样了；别的为 nil。主控重启之后只记得是哪一个
func (d *DetectorTrigger) ScriptOf() *ScriptTrouble {
	switch {
	case d == nil || d.Key != DetectorScriptFailed && d.Key != DetectorScriptLate:
		return nil
	case d.Script != nil:
		return d.Script
	}
	machine, script := SplitMachineItem(d.Target)
	return &ScriptTrouble{Machine: machine, Script: script}
}

// ContainerOf 说的是外面机器上的容器时给出是哪一个；别的为 nil
func (d *DetectorTrigger) ContainerOf() *ContainerTrouble {
	switch {
	case d == nil || d.Key != DetectorContainerStopped:
		return nil
	case d.Container != nil:
		return d.Container
	}
	machine, container := SplitMachineItem(d.Target)
	return &ContainerTrouble{Machine: machine, Container: container}
}

// MachineItemOver 不是因为好了才结束的：ItemOver*；好了的、说的不是机器上的东西的为空
func (d *DetectorTrigger) MachineItemOver() string {
	if c := d.ContainerOf(); c != nil {
		return c.Over
	}
	if v := d.DiskOf(); v != nil {
		return v.Over
	}
	if m := d.MiddlewareOf(); m != nil {
		return m.Over
	}
	if h := d.HardwareOf(); h != nil {
		return h.Over
	}
	if s := d.ScriptOf(); s != nil {
		return s.Over
	}
	return ""
}

func (w *IncidentWhat) fromMachineItem(d *DetectorTrigger) {
	w.Script, w.Container, w.Disk = d.ScriptOf().In(time.UTC), d.ContainerOf().In(time.UTC), d.DiskOf()
	w.Middleware, w.Hardware = d.MiddlewareOf(), d.HardwareOf()
	switch d.Key {
	case DetectorScriptLate:
		w.Kind = WhatScriptLate
	case DetectorContainerStopped:
		w.Kind = WhatContainerStopped
	case DetectorDiskFilling:
		w.Kind = WhatDiskFilling
	case DetectorMiddlewareTrouble:
		w.Kind = WhatMiddlewareTrouble
	case DetectorHardwareFailing:
		w.Kind = WhatHardwareFailing
	default:
		w.Kind = WhatScriptFailed
	}
}

// MachineTrouble 机器上的一样东西现在有的一件事
type MachineTrouble struct {
	Detector  string // Detector*
	ClusterID string
	Target    string // MachineItemName；同一项检测里不重
	Kind      string // 主体的类型：Entity*
	Since     time.Time
	Value     int
	Severity  string // 比这一项检测平时的重（或轻）时写上；空 = 照那一项的
	Script    *ScriptTrouble
	Container *ContainerTrouble
	Disk      *DiskTrouble
	// Middleware 说的是一套中间件时才有
	Middleware *MiddlewareTrouble
	// Hardware 说的是一台机器的盘与内存时才有
	Hardware *HardwareTrouble
}

// MachineTroubles 一轮里看到的
type MachineTroubles interface {
	All() []MachineTrouble
	// Over 之前有、现在不在 All 里的那一件为什么没有了（空 = 好了）；现在说不出它怎样时 known 为假
	Over(detector, clusterID, target string) (over string, known bool)
}

// endMachineItem 这件事没有了：留着最后知道的样子，写上是为什么（跑好了的 over 为空）。主控重启之后只记得是哪一样
func (d *DetectorTrigger) endMachineItem(over string) {
	if c := d.ContainerOf(); c != nil {
		last := *c
		last.Over = over
		d.Container = &last
		return
	}
	if v := d.DiskOf(); v != nil {
		last := *v
		last.Over = over
		d.Disk = &last
		return
	}
	if m := d.MiddlewareOf(); m != nil {
		last := *m
		last.Over = over
		d.Middleware = &last
		return
	}
	if h := d.HardwareOf(); h != nil {
		last := *h
		last.Over = over
		d.Hardware = &last
		return
	}
	last := *d.ScriptOf()
	last.Over = over
	d.Script = &last
}

// NoteMachineItem 记下机器上的一样东西这一轮怎样：t 是现在的事，没有了的为 nil、over 说为什么
func (d *DetectorTrigger) NoteMachineItem(t *MachineTrouble, over string) {
	if t == nil {
		d.endMachineItem(over)
		return
	}
	d.Script, d.Container, d.Disk, d.Middleware, d.Hardware = t.Script, t.Container, t.Disk, t.Middleware, t.Hardware
}

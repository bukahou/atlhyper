package aiops

import (
	"strings"
	"time"
)

// 自带检测「脚本失败了」「脚本没按时跑」：外面的机器上的一个脚本。机器自己没有声音了见 machine_silence.go

// 与 model.DetectorKey 里的同一个值（model 引用本包，这里引不了它）
const (
	DetectorScriptFailed = "machine_script_failed"
	DetectorScriptLate   = "machine_script_late"
)

// EntityMachineScript 主体键里的类型：外面的机器上的一个脚本
const EntityMachineScript = "machine_script"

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

// IsMachineItemDetector 这一项检测说的是机器上的一样东西：触发它的 Target 是 MachineItemName
func IsMachineItemDetector(key string) bool {
	return key == DetectorScriptFailed || key == DetectorScriptLate
}

// IsOutsideDetector 这一项检测说的是外面的机器，或它上面的东西
func IsOutsideDetector(key string) bool {
	return key == DetectorMachineSilent || IsMachineItemDetector(key)
}

// MachineItemKind 这一项检测说的那样东西的类型（主体键里的）
func MachineItemKind(detector string) string { return EntityMachineScript }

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
	// Over 不是因为跑好了才结束的：ScriptOverQuiet / ScriptOverGone
	Over string `json:"over,omitempty"`
}

// 一件关于脚本的事不是因为跑好了才结束的
const (
	ScriptOverQuiet = "quiet" // 有人让它不提醒
	ScriptOverGone  = "gone"  // 机器上没有这个脚本了，或定时器停了
)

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

func (w *IncidentWhat) fromMachineItem(d *DetectorTrigger) {
	w.Kind = WhatScriptFailed
	if d.Key == DetectorScriptLate {
		w.Kind = WhatScriptLate
	}
	if w.Script = d.Script.In(time.UTC); w.Script == nil { // 主控重启之后只记得是哪一个
		machine, script := SplitMachineItem(d.Target)
		w.Script = &ScriptTrouble{Machine: machine, Script: script}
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
	Script    *ScriptTrouble
}

// endMachineItem 这件事没有了：留着最后知道的样子，写上是为什么（跑好了的 over 为空）。主控重启之后只记得是哪一样
func (d *DetectorTrigger) endMachineItem(over string) {
	machine, item := SplitMachineItem(d.Target)
	last := ScriptTrouble{Machine: machine, Script: item}
	if d.Script != nil {
		last = *d.Script
	}
	last.Over = over
	d.Script = &last
}

// NoteMachineItem 记下机器上的一样东西这一轮怎样：t 是现在的事，没有了的为 nil、over 说为什么
func (d *DetectorTrigger) NoteMachineItem(t *MachineTrouble, over string) {
	if t == nil {
		d.endMachineItem(over)
		return
	}
	d.Script = t.Script
}

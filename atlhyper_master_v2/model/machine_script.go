package model

// ScriptState 外面的机器上的一个脚本现在怎样：几样都有时写最要紧的那一样
type ScriptState string

const (
	ScriptFailed  ScriptState = "failed"  // 最近跑完的那一次失败了
	ScriptLate    ScriptState = "late"    // 过了该跑的时刻还没有跑
	ScriptRunning ScriptState = "running" // 正在跑
	ScriptOK      ScriptState = "ok"      // 最近跑完的那一次成功了
	ScriptPaused  ScriptState = "paused"  // 定时器停着
	ScriptUnknown ScriptState = "unknown" // 跑过，不知道成没成
	ScriptNever   ScriptState = "never"   // 还没有看到它跑过
)

// ScriptStates 全部（核对规格用）
func ScriptStates() []ScriptState {
	return []ScriptState{ScriptFailed, ScriptLate, ScriptRunning, ScriptOK, ScriptPaused, ScriptUnknown, ScriptNever}
}

// MachineScript 一个脚本：表里的一行
type MachineScript struct {
	Kind    string `json:"kind"` // timer（systemd 定时器）/ cron（前面加了 atlhyper-run 的）
	Name    string `json:"name"`
	User    string `json:"user"`    // cron 的：用哪个用户跑的；定时器的为空
	Builtin bool   `json:"builtin"` // 系统自带的，页面上收起来
	Quiet   bool   `json:"quiet"`   // 有人让它不提醒

	State ScriptState `json:"state"`
	// 最近一次：什么时候开始、用了多久、退出码。定时器的后两样没有
	LastStartAt *string `json:"lastStartAt"`
	Seconds     *int64  `json:"seconds"`
	ExitCode    *int    `json:"exitCode"`
	// 平时：成功的用多久、隔多久跑一次；说不出来为 null
	UsualSeconds *int64 `json:"usualSeconds"`
	EverySeconds *int64 `json:"everySeconds"`
	// Judging 判不判它没按时跑，不判是为什么（scripts.Judging）；ExpectedAt 该跑的时刻，不判时为 null
	Judging    string  `json:"judging"`
	ExpectedAt *string `json:"expectedAt"`
	// 最近跑完的 Runs 次里失败了几次
	Failures int `json:"failures"`
	Runs     int `json:"runs"`
}

// MachineScriptCounts 一台机器上的脚本：自己加的几个；失败的、没按时跑的几个（系统自带的失败了也算）
type MachineScriptCounts struct {
	Own    int `json:"own"`
	Failed int `json:"failed"`
	Late   int `json:"late"`
}

// MachineItemQuietInput 让机器上的一样东西不提醒，或重新提醒
type MachineItemQuietInput struct {
	Kind  string `json:"kind"` // timer / cron / container
	Name  string `json:"name"`
	User  string `json:"user"`
	Quiet *bool  `json:"quiet"` // 必填，缺了不当成假
}

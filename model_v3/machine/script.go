package machine

import (
	"regexp"
	"time"
)

// ServiceName 外面的机器送来的指标在库里的 ServiceName；是哪台看主机标识
const ServiceName = "machine"

// ScriptKind 一个脚本是怎么跑起来的
type ScriptKind string

const (
	ScriptTimer ScriptKind = "timer" // systemd 的定时器
	ScriptCron  ScriptKind = "cron"  // 前面加了 atlhyper-run 的，多半是 cron 的一行
)

// RunResult 跑的这一次怎样了
type RunResult string

const (
	RunOK      RunResult = "ok"
	RunFailed  RunResult = "failed"
	RunRunning RunResult = "running" // 还没跑完
	RunUnknown RunResult = "unknown" // 知道跑过，不知道成没成
)

// itemName systemd 单元名里能有的字；atlhyper-run 写的名字也只有这些
var itemName = regexp.MustCompile(`^[A-Za-z0-9:_.@\\-]{1,128}$`)

// ValidItemName 机器上一样东西的名字收不收：名字是机器送来的，可以是任何东西，它会进通知、页面与给模型的内容
func ValidItemName(name string) bool { return itemName.MatchString(name) }

// Script 一台机器上的一个脚本
type Script struct {
	Machine string     `json:"machine"` // 登记的名字
	Kind    ScriptKind `json:"kind"`
	Name    string     `json:"name"`           // 定时器的名字（不带 .timer），或 atlhyper-run 后面写的
	User    string     `json:"user,omitempty"` // cron 的：用哪个用户跑的；定时器的不知道
	// At 最近一次看到它是什么时候。与各次开始的时刻一样，是那台机器的时钟
	At     time.Time   `json:"at"`
	Paused bool        `json:"paused,omitempty"` // 定时器停着，不会自己跑
	Runs   []ScriptRun `json:"runs"`             // 最近的几次，旧的在前；停着、还没跑过时是空的
}

// ScriptRun 跑的一次
type ScriptRun struct {
	Start  time.Time `json:"start"`
	Result RunResult `json:"result"`
	// Seconds 用了多久，ExitCode 退出码：只有 cron 的有，systemd 的两样 node-exporter 都不给
	Seconds  *int64 `json:"seconds,omitempty"`
	ExitCode *int   `json:"exitCode,omitempty"`
}

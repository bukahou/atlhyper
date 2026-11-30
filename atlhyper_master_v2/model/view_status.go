// atlhyper_master_v2/model/view_status.go
// 列表每一行的状态标签：颜色 + 代码，前端按代码出中日文
package model

// ViewStatus 一行的状态
type ViewStatus struct {
	Tone Tone   `json:"tone"`
	Code string `json:"code"` // 各列表自己的枚举，如节点的 memory_tight / disk / ok
}

// Tone 状态颜色
type Tone string

const (
	ToneOK      Tone = "ok"
	ToneWarn    Tone = "warn"
	ToneCrit    Tone = "crit"
	ToneUnknown Tone = "unknown"
)

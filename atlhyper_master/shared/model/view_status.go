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

// 工作负载的状态代码
const (
	WorkloadReady    = "ready"    // 都就绪
	WorkloadUpdating = "updating" // 正在发布
	WorkloadDegraded = "degraded" // 有一部分没就绪
	WorkloadDown     = "down"     // 一个都没就绪
	WorkloadStopped  = "stopped"  // 副本数为 0
)

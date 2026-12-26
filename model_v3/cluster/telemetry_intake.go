package cluster

import "time"

// 收数据的三种信号
const (
	IntakeTraces  = "traces"
	IntakeLogs    = "logs"
	IntakeMetrics = "metrics"
)

// TelemetryIntake Station 的采集器自己报的：最近一天有没有收不下、写不进库的，现在等着写的排了多长。
// 它自己也要写进同一个库才看得到：库写不进去的那段时间里没有这份数，恢复之后补上
type TelemetryIntake struct {
	// Lost 收下了、一直没能写进库、最后丢掉的
	Lost []IntakeLoss `json:"lost"`
	// Refused 没收下、退回发送方的。发送方重发一次就再数一次，所以比真的少了的多
	Refused []IntakeLoss `json:"refused"`
	// QueuePct 等着写进库的占队列的百分之几，几条队列里取最满的；QueueAt 是这个读数的时刻
	QueuePct float64   `json:"queuePct"`
	QueueAt  time.Time `json:"queueAt"`
}

// IntakeLoss 一种信号少了多少条，从什么时候到什么时候
type IntakeLoss struct {
	Signal  string    `json:"signal"`
	Items   int64     `json:"items"`
	FirstAt time.Time `json:"firstAt"`
	LastAt  time.Time `json:"lastAt"`
}

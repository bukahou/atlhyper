package model

// TelemetryIntake 最近一天里有没有收不下、写不进库的数据，由 Station 的采集器自己报。
// 库写不进去的那段时间里它也进不来，恢复之后才补上；那时靠各信号「数据停在什么时候」说
type TelemetryIntake struct {
	// Lost 收下了、一直没能写进库、最后丢掉的
	Lost []IntakeLoss `json:"lost"`
	// Refused 没收下、退回发送方的。重发一次就再数一次；节点指标与容器日志会补上，应用发来的可能少一部分
	Refused []IntakeLoss `json:"refused"`
	// LostLastAt 几种信号里最后一次丢是什么时候；RefusedFrom、RefusedTo 没收下的从什么时候到什么时候。没有过时为 null
	LostLastAt  *string `json:"lostLastAt"`
	RefusedFrom *string `json:"refusedFrom"`
	RefusedTo   *string `json:"refusedTo"`
	// QueuePct 等着写进库的占队列的百分之几，几条队列里取最满的；没有最近的读数时为 null
	QueuePct *float64 `json:"queuePct"`
	// QueueFilling 排到一半以上：写库跟不上，满了之后就不再收
	QueueFilling bool `json:"queueFilling"`
	// Recent 最近一小时里丢过、或没收下过
	Recent bool `json:"recent"`
}

// IntakeLoss 一种信号少了多少条，从什么时候到什么时候
type IntakeLoss struct {
	Signal  string `json:"signal"` // traces / logs / metrics
	Items   int64  `json:"items"`
	FirstAt string `json:"firstAt"` // RFC 3339，UTC
	LastAt  string `json:"lastAt"`
}

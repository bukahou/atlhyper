package metrics

import "time"

// OOMKills 一段时间里新增了几个因为内存不够被终止的进程
type OOMKills struct {
	Count int64 `json:"count"`
	// From 这段时间里最早的一次采样：刚接上的不够 24 小时
	From time.Time `json:"from"`
}

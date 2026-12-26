package command

import "time"

// MaxQueryTimings 一条指令的用时里最多列几条查询
const MaxQueryTimings = 32

// Timing 这条指令在 Agent 上的时间花在哪：依次发了哪几条查询、各等了多久、各跑了多久（主控据此记链路的段）
type Timing struct {
	Queries []QueryTiming `json:"queries,omitempty"`
	// Omitted 超过 MaxQueryTimings、没列出来的条数
	Omitted int `json:"omitted,omitempty"`
}

// QueryTiming 一条查询的用时
type QueryTiming struct {
	// Operation / Table 哪种语句、查的哪张表，如 SELECT、otel_traces；⛔ 不带语句原文与参数
	Operation string `json:"operation"`
	Table     string `json:"table,omitempty"`
	// Offset 从开始执行这条指令到要发这条查询；Wait 等空位；Run 从发出到读完
	Offset time.Duration `json:"offset"`
	Wait   time.Duration `json:"wait"`
	Run    time.Duration `json:"run"`
	Failed bool          `json:"failed,omitempty"`
}

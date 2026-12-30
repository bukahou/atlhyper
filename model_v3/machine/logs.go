package machine

import "time"

// 外面的机器的日志单独一张表：不与集群里应用的混，各处按服务数条数、数错误的查询都不会数到它们
const LogsTable = "otel_logs_machines"

// 一条日志从哪里来（LogSource*），写在属性 AttrLogSource 里
const (
	LogSourceJournal   = "journal"   // 系统日志
	LogSourceContainer = "container" // Docker 容器的标准输出
	LogSourceFile      = "file"      // 点名的文件
)

// 日志的属性。Station 按认得的几样重写，机器送来的别的属性都不要
const (
	AttrLogSource = "source"
	// AttrLogOrigin 具体是哪一个：系统日志的单元（没有单元的是程序名）、容器的编号、文件的路径
	AttrLogOrigin     = "origin"
	AttrLogIdentifier = "identifier" // 系统日志：程序名
	AttrLogStream     = "stream"     // 容器：stdout / stderr
)

// 每台机器每分钟最多收多少日志（压缩前），按日志自己的时刻算：断开之后补传的，不会因为一下子到了一堆就丢掉
const MaxLogBytesPerMinute = 1 << 20

// LogDrop 一台机器最近一小时里超过上限、没有收的日志
type LogDrop struct {
	Machine string    `json:"machine"`
	Lines   int64     `json:"lines"`
	Bytes   int64     `json:"bytes"`
	LastAt  time.Time `json:"lastAt"` // 最近一条没收的是什么时候的
}

// LogEntry 一条日志
type LogEntry struct {
	Timestamp time.Time `json:"timestamp"`
	Severity  string    `json:"severity"`
	Level     string    `json:"level"`  // 级别类别：error / warn / info / other
	Source    string    `json:"source"` // LogSource*
	// Origin 具体是哪一个：单元、容器的名字（不知道名字的写编号）、文件的路径
	Origin     string `json:"origin"`
	Identifier string `json:"identifier,omitempty"` // 系统日志：程序名
	Stream     string `json:"stream,omitempty"`     // 容器：stdout / stderr
	Body       string `json:"body"`
}

// LogOrigin 同样的时间段与级别、关键词下，一个来源有几条
type LogOrigin struct {
	Source string `json:"source"`
	Origin string `json:"origin"`
	Count  int64  `json:"count"`
	Errors int64  `json:"errors"`
}

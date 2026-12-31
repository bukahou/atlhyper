package model

import "time"

// 历史从哪里来（HistorySpan.Source）
const (
	HistoryLive   = "live"   // 现查 ClickHouse，或最近一小时的快照
	HistoryStored = "stored" // 主控自己存着的，按小时或按天，每格有最低、平均、最高
)

// HistorySpan 这份历史从哪里来、多长一格、从哪一刻开始有数
type HistorySpan struct {
	Source string `json:"source"`
	// StepSeconds 一格多长：3600 或 86400（一天从 UTC 0 点起）；现查的不带
	StepSeconds int64 `json:"stepSeconds,omitempty"`
	// DataFrom 这一类从哪一刻开始存着（再往前是装上之前，不是没有用量）；一格都没存时不带，现查的也不带
	DataFrom *time.Time `json:"dataFrom,omitempty"`
}

// MountHistory 一个已挂载的分区用了多少（百分比）。同一个设备挂在几处时只有路径最短的那一处
type MountHistory struct {
	Mount      string            `json:"mount"`
	Device     string            `json:"device"`
	TotalBytes int64             `json:"totalBytes"` // 最近一格里一共多大
	Used       []TimeSeriesPoint `json:"used"`
}

// DiskHistory 一块整盘的读写（字节每秒）
type DiskHistory struct {
	Device  string            `json:"device"`
	Primary bool              `json:"primary"` // 最近一格里是不是主磁盘（diskRead、diskWrite 那两条画的那一块）
	Read    []TimeSeriesPoint `json:"read"`
	Write   []TimeSeriesPoint `json:"write"`
}

package cluster

// ProbeExport 的取值
const (
	// ProbeExportOTLP 结果以 OTLP 指标发给采集器
	ProbeExportOTLP = "otlp"
	// ProbeExportNone 没配 OTLP 出口：探测照跑，结果不发出（页面上没有数据）
	ProbeExportNone = "none"
)

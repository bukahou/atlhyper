package insight

// SLO 的数据还不满目标窗口时说的（刚装好，或保留期比目标窗口短）。清单（Codes）在 codes.go
const (
	CodeSLOTooEarly       = "slo.too_early"        // {count, dataSeconds}：几个入口的数据还太少，先不下结论
	CodeSLOPartialData    = "slo.partial_data"     // {dataSeconds, span}：只有这么久的数据，还不满目标窗口，按已有的判
	CodeSLODomainTooEarly = "slo.domain_too_early" // {dataSeconds, requests, failed}：这个入口的数据还太少，先不下结论
)

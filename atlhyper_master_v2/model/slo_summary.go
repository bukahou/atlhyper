package model

// SLOSummary 各入口按自己的目标窗口达标与否的汇总（与查看窗口无关）：SLO 页顶上的四个数、总览的「N 个入口里 N 个达标」用的是同一份
type SLOSummary struct {
	TotalServices int `json:"totalServices"`
	TotalDomains  int `json:"totalDomains"`
	HealthyCount  int `json:"healthyCount"`
	WarningCount  int `json:"warningCount"`
	CriticalCount int `json:"criticalCount"`
	// AvgAvailability / AvgErrorBudget 判得出达没达标的入口（目标窗口里有请求）的平均；一个都没有时为 null（⛔ 不当成 0%）
	AvgAvailability *float64 `json:"avgAvailability"`
	AvgErrorBudget  *float64 `json:"avgErrorBudget"`
	// TotalRPS 判得出的入口在目标窗口里的每秒请求数之和
	TotalRPS float64 `json:"totalRps"`
	// 新界面的四个数：达标几个（状态 healthy）、一共几个、错误预算剩得最少的入口（剩余百分比）、P95 最慢的入口（毫秒）；没有判得出的入口时后两项为 null
	Passing int `json:"passing"`
	Total   int `json:"total"`
	// Judged 判得出达没达标的入口（目标窗口里有请求、数据不太少）= Total − NoData − NotCollected − TooEarly；Passing 是其中达标的
	Judged int `json:"judged"`
	// NoData 目标窗口里没有请求的入口（状态 unknown：既不算达标也不算没达标）
	NoData int `json:"noData"`
	// NotCollected 这一轮快照里没有目标窗口数据的入口（状态 unknown，不拿别的窗口顶替）
	NotCollected int `json:"notCollected"`
	// TooEarly 数据还太少、先不下结论的入口（状态 unknown，见 SLOPartialData）
	TooEarly int `json:"tooEarly"`
	// DataSpanSeconds 数据不满目标窗口时实际有多久的（秒，各入口里最长的）；都满了、或说不准时为 null
	DataSpanSeconds *int64 `json:"dataSpanSeconds"`
	// WindowDays 各入口的目标窗口（天）都一样时是那个天数；各不相同或没有入口时为 0
	WindowDays     int           `json:"windowDays"`
	TightestBudget *SLOHostValue `json:"tightestBudget"`
	Slowest        *SLOHostValue `json:"slowest"`
}

// SLOPartialData 数据还不满目标窗口（刚开始收，或保留期比目标窗口短）
type SLOPartialData struct {
	// SpanSeconds 实际有多久的数据
	SpanSeconds int64 `json:"spanSeconds"`
	// Enough 够不够判达没达标；不够时状态为 unknown、预算为 null
	Enough bool `json:"enough"`
}

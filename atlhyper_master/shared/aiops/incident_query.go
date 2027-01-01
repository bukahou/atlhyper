// incident_query.go 事件的查询：列表的筛选项与个数、统计、同一主体的历史事件。

package aiops

import "time"

// IncidentStats 事件统计
type IncidentStats struct {
	TotalIncidents  int              `json:"totalIncidents"`
	ActiveIncidents int              `json:"activeIncidents"`
	MTTR            float64          `json:"mttr"`
	RecurrenceRate  float64          `json:"recurrenceRate"`
	BySeverity      map[string]int   `json:"bySeverity"`
	ByState         map[string]int   `json:"byState"`
	TopRootCauses   []RootCauseCount `json:"topRootCauses"`
}

// RootCauseCount 根因统计
type RootCauseCount struct {
	EntityKey string `json:"entityKey"`
	Count     int    `json:"count"`
}

// IncidentPattern 历史事件模式
// IncidentSimilar 同一主体在这起事件开始前 WindowDays 天里出过的事件（不含这一起）
type IncidentSimilar struct {
	WindowDays int `json:"windowDays"`
	Count      int `json:"count"`
	// MedianDurationS 一般持续多久（中位数，一起很长的不会把它拉高）；能算时长的不到 2 起为 null。MaxDurationS 最长的一起；没有时为 0。
	// 时长都是异常持续（到风险回落），旧事件含当时的清除保持期；失联关闭的（不知道何时结束）不算在内
	MedianDurationS *int64 `json:"medianDurationS"`
	MaxDurationS    int64  `json:"maxDurationS"`
	// MeasuredCount 中位数与最长按几起算的（Count 里去掉失联关闭的）；LostCount 失联关闭、没算进时长的几起
	MeasuredCount int                   `json:"measuredCount"`
	LostCount     int                   `json:"lostCount"`
	Recent        []IncidentSimilarItem `json:"recent"` // 最近的几起，新的在前
	// Times 最近的几起加上这一起，各是什么时候、坏了多久：早的在前
	Times []IncidentSimilarTime `json:"times"`
}

// IncidentSimilarTime 「以前几次的时刻」的一行
type IncidentSimilarTime struct {
	ID        string    `json:"id"`
	StartedAt time.Time `json:"startedAt"`
	DurationS int64     `json:"durationS"` // 不超过从开始到现在
	// EndUnknown 因失联关闭：不知道何时结束，页面不写时长
	EndUnknown bool `json:"endUnknown"`
	Self       bool `json:"self"` // 就是这一起
}

// IncidentSimilarItem 以前的一起
type IncidentSimilarItem struct {
	ID        string    `json:"id"`
	StartedAt time.Time `json:"startedAt"`
	DurationS int64     `json:"durationS"`
	Severity  string    `json:"severity"`
	State     string    `json:"state"`
	// EndUnknown 那一起因失联关闭：不知道何时结束，页面不写时长（durationS 照旧；中位数与最长不算它）
	EndUnknown bool `json:"endUnknown"`
}

type IncidentPattern struct {
	EntityKey      string      `json:"entityKey"`
	PatternCount   int         `json:"patternCount"`
	AvgDuration    float64     `json:"avgDuration"`
	LastOccurrence time.Time   `json:"lastOccurrence"`
	CommonMetrics  []string    `json:"commonMetrics"`
	Incidents      []*Incident `json:"incidents"`
}

// IncidentQueryOpts 事件查询选项
type IncidentQueryOpts struct {
	ClusterID string
	State     string
	Severity  string
	// From / To 按开始时间切，左闭右开 [From, To)；零值不限
	From   time.Time
	To     time.Time
	Limit  int
	Offset int
	// Grouped 受影响事件不单独列出（折叠到源头的 Impacted 里）
	Grouped bool
	// Phase PhaseActive = 进行中（warning / incident）；PhaseResolved = 已恢复（recovery / stable）；空 = 不限
	Phase string
	// Unowned 只要进行中且没人认领的（计划内的中断不需要认领，不在里面）
	Unowned bool
	// PostmortemPending 只要已恢复、复盘还没完成的：复盘记录在 PostmortemPendingStatuses 里，
	// 或还没有记录且严重度在 PostmortemRequiredSeverities 里（状态与严重度由调用方按复盘的规则给）
	PostmortemPending            bool
	PostmortemPendingStatuses    []string
	PostmortemRequiredSeverities []string
	// Expected 计划内的中断：ExpectedExclude 不列、ExpectedOnly 只列；空 = 都列。转成正常故障的不算计划内
	Expected string
	// ExcludeSubjectNamespaces 主体在这些命名空间里的事件不算（列表与总数都不算）：给 AI 的事件先去掉测试工具名单再分页、计数
	ExcludeSubjectNamespaces []string
	// Among 不为 nil 时只要这几起
	Among []string
	// ActiveFirst 还没好的排在前面（事件页）；不给时只按最近一次出问题的时刻
	ActiveFirst bool
	// Unclear 只要查完了但没查清的（查询层据结论定 Among）
	Unclear bool
	// Repeated 只要反复出现的，一个对象的一种事只给最近的一起（查询层据规则定 Among，见 RepeatedOf）
	Repeated bool
	// Described 每一起都要写得出「出了什么事」：没有存下的旧事件另读证据（只给一页页列出来的地方用）
	Described bool
}

// 事件列表的阶段筛选
const (
	PhaseActive   = "active"
	PhaseResolved = "resolved"
)

// IncidentCounts 事件列表各筛选的个数（与列表同一个集群、同一种归并视图）
type IncidentCounts struct {
	All               int `json:"all"`
	Active            int `json:"active"`
	Resolved          int `json:"resolved"`
	Unowned           int `json:"unowned"`
	PostmortemPending int `json:"postmortemPending"`
	// Unclear 查完了但没查清的（起）；Repeated 反复出现的对象有几个（不是几起）
	Unclear  int `json:"unclear"`
	Repeated int `json:"repeated"`
	// Expected 计划内的中断有几起（上面各项都不含它们；转成正常故障的不算计划内）
	Expected int `json:"expected"`
}

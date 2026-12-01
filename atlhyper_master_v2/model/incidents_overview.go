// atlhyper_master_v2/model/incidents_overview.go
// 新界面事件页顶上的四个数与「最近 7 天每天几起」（GET /api/v2/aiops/incidents/overview）
package model

// IncidentsOverview 事件页的汇总；日期按请求带的时区切（tz，缺省 UTC）
type IncidentsOverview struct {
	TZ string `json:"tz"`
	// Active 仍在异常中的（warning / incident）；ActiveFirst 其中开始得最早的一起，没有时为 null
	Active      int                 `json:"active"`
	ActiveFirst *IncidentRefSummary `json:"activeFirst"`
	// Last7d 最近 7 天开始的事件数，其中严重（critical / high）几起
	Last7d       int `json:"last7d"`
	Last7dSevere int `json:"last7dSevere"`
	// MTTRSeconds 最近 7 天已恢复事件的平均持续；MTTRPrevWeekSeconds 再往前 7 天的；没有已恢复的为 null
	MTTRSeconds         *float64 `json:"mttrSeconds"`
	MTTRPrevWeekSeconds *float64 `json:"mttrPrevWeekSeconds"`
	// LastResolvedAt 最近 14 天里最后一起事件恢复的时刻（UTC 的 RFC 3339）；没有时为 null
	LastResolvedAt *string `json:"lastResolvedAt"`
	// Recurring 30 天内出事最多的主体（根因实体），最多 3 个
	Recurring []SubjectCount `json:"recurring"`
	// Daily 最近 7 天每天的事件数（按开始时间），从早到晚
	Daily []IncidentDay `json:"daily"`
}

// IncidentRefSummary 一起事件的编号与主体名
type IncidentRefSummary struct {
	ID          string `json:"id"`
	SubjectName string `json:"subjectName"`
	Severity    string `json:"severity"`
}

// SubjectCount 一个实体与它的次数
type SubjectCount struct {
	EntityKey string `json:"entityKey"`
	Name      string `json:"name"`
	Count     int    `json:"count"`
}

// IncidentDay 一天的事件数：critical / high 记作严重，其余记作警告
type IncidentDay struct {
	Day      string `json:"day"` // YYYY-MM-DD（请求的时区）
	Warning  int    `json:"warning"`
	Critical int    `json:"critical"`
}
